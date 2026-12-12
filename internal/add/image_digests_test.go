package add

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rdt/internal/history"
)

const (
	amdDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	armDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	oldDigest = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

func TestImageDigestsOffline(t *testing.T) {
	const compose = `x-copy: &image nginx:latest
x-service: &base {image: nginx:latest}
services:
  tagged: {image: nginx:latest}
  pinned: {image: nginx@` + amdDigest + `}
  refresh: {image: nginx:latest@` + amdDigest + `}
  implicit: {image: nginx}
  interpolated: {image: "${REGISTRY_AUTH}"}
  authenticated: {image: "name:private-value@private.invalid/nginx:latest"}
  external: {image: private.invalid/nginx:latest}
  private: {image: project/private:latest}
  copy: {image: *image}
  inherit: {<<: *base, image: nginx:latest}
  build: {image: nginx:latest, build: .}
  extends: {extends: {file: another.yaml, service: other}, image: nginx:latest}
  windows: {image: nginx:latest, platform: windows/amd64}
`
	path := writeImageUpdateFixture(t, compose)
	transport := imageUpdateTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("offline inspection attempted a lookup")
		return nil, nil
	})
	rows, err := inspectImageDigests(t.Context(), path, "", false, transport)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		switch row.Service {
		case "tagged", "refresh":
			if row.Status != "unresolved" || row.Registry != "docker.io" || row.ProposedImage != "" {
				t.Errorf("unexpected offline result: %+v", row)
			}
		case "pinned":
			if row.Status != "pinned" || row.CurrentDigest != amdDigest || !strings.Contains(row.Reason, "no tag to refresh") {
				t.Errorf("unexpected digest-only result: %+v", row)
			}
		default:
			if row.Status != "skipped" || row.Reason == "" {
				t.Errorf("expected reason for skipped service: %+v", row)
			}
		}
		if strings.Contains(fmt.Sprint(row), "private-value") || strings.Contains(fmt.Sprint(row), "REGISTRY_AUTH") {
			t.Errorf("inspection exposed credential material: %+v", row)
		}
	}
	if len(rows) != 13 {
		t.Fatalf("got %d rows: %+v", len(rows), rows)
	}
	assertDigestFile(t, path, compose)
}

func TestImageDigestReviewApplyAndRefresh(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const compose = "\ufeff# header\r\nservices:\r\n" +
		"  amd: {image: 'nginx:1.28', platform: linux/amd64} # keep comment\r\n" +
		"  arm:\r\n    image: nginx:1.28 # keep image comment\r\n    platform: linux/arm64\r\n" +
		"  index: {image: nginx:1.28}\r\n" +
		"  pinned: {image: nginx@" + amdDigest + "}\r\n" +
		"  refresh: {image: nginx:1.28@" + oldDigest + "}\r\n" +
		"  static: {image: nginx:1.28@" + amdDigest + ", platform: linux/amd64}\r\n" +
		"x-credentials: {secret: untouched}\r\n"
	path := writeImageUpdateFixture(t, compose)
	manifest := digestIndexFixture(amdDigest)
	requests := 0
	transport := imageUpdateTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.Body != nil || req.Header.Get("Cookie") != "" {
			t.Fatalf("unexpected metadata request: %s %s", req.Method, req.URL)
		}
		switch req.Host {
		case "auth.docker.io":
			if req.URL.Path != "/token" || req.URL.Query().Get("service") != "registry.docker.io" ||
				req.URL.Query().Get("scope") != "repository:library/nginx:pull" || req.Header.Get("Authorization") != "" {
				t.Fatalf("invalid token request: %s", req.URL)
			}
			return imageUpdateResponse(200, `{"token":"test.anonymous.token"}`), nil
		case "registry-1.docker.io":
			if req.URL.Path != "/v2/library/nginx/manifests/1.28" || req.Header.Get("Authorization") != "Bearer test.anonymous.token" ||
				!strings.Contains(req.Header.Get("Accept"), ociImageIndex) || !strings.Contains(req.Header.Get("Accept"), dockerManifestList) {
				t.Fatalf("invalid manifest request: %s", req.URL)
			}
			return digestManifestFixture(ociImageIndex, manifest), nil
		default:
			t.Fatalf("unapproved metadata host: %s", req.Host)
			return nil, nil
		}
	})
	preview := func(service string) []ImageDigest {
		t.Helper()
		rows, err := inspectImageDigests(t.Context(), path, service, true, transport)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := preview("")
	if requests != 2 || len(rows) != 6 {
		t.Fatalf("got %d requests, rows %+v", requests, rows)
	}
	if !reflect.DeepEqual(rows, preview("")) {
		t.Fatal("identical tag metadata gave different previews")
	}
	if rows[0].Service != "amd" || rows[0].ResolvedDigest != amdDigest || rows[0].DigestKind != "platform_manifest" ||
		rows[1].Service != "arm" || rows[1].ResolvedDigest != armDigest || rows[1].ResolvedPlatform != "linux/arm64/v8" ||
		rows[2].Service != "index" || rows[2].DigestKind != "image_index" || rows[2].ResolvedDigest != imageDigestOf(manifest) ||
		rows[3].Status != "pinned" || rows[4].Status != "refresh_available" || rows[4].CurrentDigest != oldDigest ||
		rows[5].Status != "up_to_date" || rows[5].ProposedImage != "" {
		t.Fatalf("unexpected digest recommendations: %+v", rows)
	}
	assertDigestFile(t, path, compose)

	// The tag moves after review. Apply must use the exact old recommendation.
	manifest = digestIndexFixture(oldDigest)
	apply := func(row ImageDigest) ChangeResult {
		t.Helper()
		result, err := ApplyImageDigest(path, row.Service, row.CurrentImage, row.Platform, row.ResolvedDigest)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	beforeApply := requests
	if result := apply(rows[0]); result.Status != Applied {
		t.Fatalf("unexpected apply result: %+v", result)
	}
	changed := strings.Replace(compose, "'nginx:1.28'", "'nginx:1.28@"+amdDigest+"'", 1)
	assertDigestFile(t, path, changed)
	if result := apply(rows[0]); result.Status != "unchanged" || len(result.Files) != 0 {
		t.Fatalf("repeat apply was not a no-op: %+v", result)
	}
	if requests != beforeApply {
		t.Fatalf("apply made metadata requests: %d before, %d after", beforeApply, requests)
	}
	journal, err := History(filepath.Dir(path))
	if err != nil || len(journal.Entries) != 1 || journal.Entries[0].Operation != history.ImageDigest || journal.Entries[0].Status != history.Committed {
		t.Fatalf("expected one committed digest operation: %+v, %v", journal, err)
	}

	refresh := preview("amd")[0]
	if refresh.Status != "refresh_available" || refresh.CurrentDigest != amdDigest || refresh.ResolvedDigest != oldDigest {
		t.Fatalf("expected tag drift to be displayed as a refresh: %+v", refresh)
	}
	if result := apply(refresh); result.Status != Applied {
		t.Fatalf("unexpected refresh result: %+v", result)
	}
	changed = strings.Replace(changed, "'nginx:1.28@"+amdDigest+"'", "'nginx:1.28@"+oldDigest+"'", 1)
	assertDigestFile(t, path, changed)
}

func TestApplyImageDigestRejectsStaleReview(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const compose = "services:\n  app:\n    image: nginx:latest # keep this\n    platform: linux/arm64\n"
	path := writeImageUpdateFixture(t, compose)
	for _, request := range []struct{ image, platform string }{
		{"nginx:1.28", "linux/arm64"}, {"nginx:latest", "linux/amd64"}, {"nginx:latest", ""},
		{"nginx:latest@" + oldDigest, "linux/arm64"},
	} {
		_, err := ApplyImageDigest(path, "app", request.image, request.platform, amdDigest)
		if err == nil || !strings.Contains(err.Error(), "changed since review") {
			t.Errorf("stale review %+v was accepted: %v", request, err)
		}
		assertDigestFile(t, path, compose)
	}
	if result, err := ApplyImageDigest(path, "app", "nginx:latest", "linux/arm64", armDigest); err != nil || result.Status != Applied {
		t.Fatalf("literal field apply failed: %+v, %v", result, err)
	}
	assertDigestFile(t, path, strings.Replace(compose, "nginx:latest", "nginx:latest@"+armDigest, 1))
}

func TestImageDigestLookupFailures(t *testing.T) {
	const compose = "services: {a: {image: nginx:latest}, b: {image: redis:latest}}\n"
	path := writeImageUpdateFixture(t, compose)
	for _, tc := range []struct {
		name, reason string
		manifest     func() (*http.Response, error)
	}{
		{"connection", "failed or timed out", func() (*http.Response, error) {
			return nil, errors.New("test.secret.token")
		}},
		{"redirect", "HTTP 307", func() (*http.Response, error) {
			resp := imageUpdateResponse(http.StatusTemporaryRedirect, "test.secret.token")
			resp.Header.Set("Location", "https://unapproved.invalid")
			return resp, nil
		}},
		{"rate limited", "rate limit", func() (*http.Response, error) {
			return imageUpdateResponse(http.StatusTooManyRequests, "test.secret.token"), nil
		}},
		{"digest mismatch", "does not match", func() (*http.Response, error) {
			resp := digestManifestFixture(ociImageIndex, digestIndexFixture(amdDigest))
			resp.Header.Set("Docker-Content-Digest", oldDigest)
			return resp, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := imageUpdateTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				switch req.Host {
				case "auth.docker.io":
					return imageUpdateResponse(200, `{"token":"test.secret.token"}`), nil
				case "registry-1.docker.io":
					return tc.manifest()
				default:
					t.Fatalf("followed an unexpected URL: %s", req.URL)
					return nil, nil
				}
			})
			rows, err := inspectImageDigests(t.Context(), path, "", true, transport)
			if err != nil || len(rows) != 2 {
				t.Fatalf("got %+v, %v", rows, err)
			}
			for _, row := range rows {
				if row.Status != "lookup_failed" || row.ProposedImage != "" || !strings.Contains(row.Reason, tc.reason) ||
					strings.Contains(fmt.Sprint(row), "test.secret.token") {
					t.Errorf("unexpected failure result: %+v", row)
				}
			}
			if tc.name == "rate limited" && calls != 2 {
				t.Errorf("lookups continued after the rate limit: %d requests", calls)
			}
			assertDigestFile(t, path, compose)
		})
	}
}

func TestImageDigestRejectsAmbiguousPlatform(t *testing.T) {
	const compose = `services:
  ambiguous: {image: nginx:latest, platform: linux/arm}
  exact: {image: nginx:latest, platform: linux/arm/v7}
  missing: {image: nginx:latest, platform: linux/s390x}
  single: {image: redis:latest}
  standalone: {image: redis:latest, platform: linux/arm64}
`
	path := writeImageUpdateFixture(t, compose)
	index := `{"schemaVersion":2,"manifests":[` +
		fmt.Sprintf(`{"mediaType":%q,"digest":%q,"platform":{"os":"linux","architecture":"arm","variant":"v6"}},`, dockerImageManifest, amdDigest) +
		fmt.Sprintf(`{"mediaType":%q,"digest":%q,"platform":{"os":"linux","architecture":"arm","variant":"v7"}}]}`, dockerImageManifest, armDigest)
	manifest := fmt.Sprintf(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":%q},"layers":[]}`, amdDigest)
	transport := imageUpdateTransport(func(req *http.Request) (*http.Response, error) {
		if req.Host == "auth.docker.io" {
			return imageUpdateResponse(200, `{"token":"test.token"}`), nil
		}
		if strings.Contains(req.URL.Path, "/nginx/") {
			return digestManifestFixture(dockerManifestList, index), nil
		}
		return digestManifestFixture(dockerImageManifest, manifest), nil
	})
	rows, err := inspectImageDigests(t.Context(), path, "", true, transport)
	if err != nil || len(rows) != 5 {
		t.Fatalf("got %+v, %v", rows, err)
	}
	if rows[0].Status != "skipped" || !strings.Contains(rows[0].Reason, "multiple manifests") ||
		rows[1].ResolvedDigest != armDigest || rows[1].ResolvedPlatform != "linux/arm/v7" ||
		rows[2].Status != "skipped" || !strings.Contains(rows[2].Reason, "no manifest matches") ||
		rows[3].DigestKind != "image_manifest" || rows[3].ResolvedDigest != imageDigestOf(manifest) ||
		rows[4].Status != "skipped" || !strings.Contains(rows[4].Reason, "standalone manifest") {
		t.Fatalf("unexpected platform results: %+v", rows)
	}
}

func digestIndexFixture(amd string) string {
	return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[`+
		`{"mediaType":%q,"digest":%q,"platform":{"os":"linux","architecture":"amd64"}},`+
		`{"mediaType":%q,"digest":%q,"platform":{"os":"linux","architecture":"arm64","variant":"v8"}}]}`,
		ociImageIndex, ociImageManifest, amd, ociImageManifest, armDigest)
}

func digestManifestFixture(mediaType, body string) *http.Response {
	resp := imageUpdateResponse(http.StatusOK, body)
	resp.Header.Set("Content-Type", mediaType)
	resp.Header.Set("Docker-Content-Digest", imageDigestOf(body))
	return resp
}

func imageDigestOf(body string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body)))
}

func assertDigestFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("unexpected Compose contents: %q, %v; want %q", data, err, want)
	}
}
