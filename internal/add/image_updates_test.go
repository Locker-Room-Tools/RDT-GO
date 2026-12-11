package add

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type imageUpdateTransport func(*http.Request) (*http.Response, error)

func (request imageUpdateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return request(req)
}

func TestCheckImageUpdates(t *testing.T) {
	const compose = `x-nginx: &web
  image: nginx:1.9.9
services:
  app: {<<: *web}
  app2: {image: docker.io/library/nginx:1.9}
  old: {image: nginx:1.8.0}
  current: {image: nginx:1.10.2}
  prerelease: {image: nginx:1.8.0-rc.1}
  digest: {image: nginx:1.9.9@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef}
  floating: {image: nginx:latest}
  untagged: {image: nginx}
  variant: {image: nginx:1.9.0-alpine}
  registry: {image: registry.invalid:5000/deploy/private:1.9.9}
  namespace: {image: deploy/private:1.9.9}
  unknown: {image: private:1.9.9}
  variable: {image: "${PRIVATE_IMAGE:-nginx:1.9.9}"}
  local: {build: .}
`
	path := writeImageUpdateFixture(t, compose)
	calls := 0
	transport := imageUpdateTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		expected := fmt.Sprintf("https://hub.docker.com/v2/namespaces/library/repositories/nginx/tags?page_size=100&page=%d", calls)
		if req.Method != http.MethodGet || req.URL.String() != expected || req.Body != nil ||
			req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatalf("unexpected tag request %s %s", req.Method, req.URL)
		}
		switch calls {
		case 1:
			return imageUpdateResponse(200, `{"next":"https://untrusted.invalid/private","results":[{"name":"2.10.0"},{"name":"1.20.0-rc.1"},{"name":"1.9.10"},{"name":"1.11"}]}`), nil
		case 2:
			return imageUpdateResponse(200, `{"next":null,"results":[{"name":"1.10.2"},{"name":"1.12.0-alpine"},{"name":"1.10.0"},{"name":"v1.13.0"},{"name":"1.9.99"}]}`), nil
		default:
			t.Fatal("sent more requests than needed")
			return nil, nil
		}
	})
	results, err := checkImageUpdates(context.Background(), path, transport)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(results) != 14 {
		t.Fatalf("got %d requests and %d results", calls, len(results))
	}
	expected := map[string]string{
		"app": "1.10.2", "app2": "1.11", "old": "1.10.2", "current": "no_update_found",
		"prerelease": "ambiguous tag", "digest": "pinned by digest", "floating": "ambiguous tag",
		"untagged": "ambiguous tag", "variant": "ambiguous tag", "registry": "unsupported registry",
		"namespace": "public Docker Official Images allowlist", "unknown": "public Docker Official Images allowlist",
		"variable": "literal reference", "local": "no image defined",
	}
	for _, row := range results {
		want := expected[row.Service]
		switch row.Status {
		case "update_available":
			if row.ProposedTag != want || row.Registry != "docker.io" || row.Image != "library/nginx" || row.CurrentTag == "" {
				t.Errorf("%s: expected nginx update to %s, got %+v", row.Service, want, row)
			}
		case "no_update_found":
			if want != row.Status || row.ProposedTag != "" {
				t.Errorf("%s: expected %s, got %+v", row.Service, want, row)
			}
		case "skipped":
			if want == "" || !strings.Contains(row.Reason, want) || row.ProposedTag != "" {
				t.Errorf("%s: expected skip reason containing %q, got %+v", row.Service, want, row)
			}
		default:
			t.Errorf("unexpected result %+v", row)
		}
		delete(expected, row.Service)
	}
	if len(expected) != 0 {
		t.Fatalf("missing results for %v", expected)
	}
	data, err := os.ReadFile(path)
	entries, readErr := os.ReadDir(filepath.Dir(path))
	if err != nil || readErr != nil || string(data) != compose || len(entries) != 1 {
		t.Fatalf("check changed project files: %v, %v, %v", entries, err, readErr)
	}
}

func TestCheckImageUpdatesRateLimit(t *testing.T) {
	path := writeImageUpdateFixture(t, "services: {a: {image: nginx:1.2.3}, b: {image: redis:1.2.3}}")
	calls := 0
	transport := imageUpdateTransport(func(*http.Request) (*http.Response, error) {
		calls++
		response := imageUpdateResponse(http.StatusTooManyRequests, "")
		response.Header.Set("Retry-After", "3600")
		return response, nil
	})
	results, err := checkImageUpdates(context.Background(), path, transport)
	if err != nil || calls != 1 || len(results) != 2 {
		t.Fatalf("expected one request and two results, got %d, %+v, %v", calls, results, err)
	}
	for _, row := range results {
		if row.Status != "lookup_failed" || row.Reason != "check reached the Docker Hub rate limit" || row.ProposedTag != "" {
			t.Errorf("unexpected rate limit result: %+v", row)
		}
	}
}

func TestCheckImageUpdatesBounds(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantCalls  int
		wantStatus string
		wantReason string
	}{
		{"redirect", http.StatusFound, "", 1, "lookup_failed", "tag request to Docker Hub returned HTTP 302"},
		{"large response", http.StatusOK, strings.Repeat(" ", imageTagBodySize+1), 1, "lookup_failed", "could not read the Docker Hub tag response within the size limit"},
		{"page limit", http.StatusOK, `{"next":"https://untrusted.invalid","results":[]}`, imageTagPages, "no_update_found", "bounded pages"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeImageUpdateFixture(t, "services: {app: {image: nginx:1.2.3}}")
			calls := 0
			transport := imageUpdateTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != "hub.docker.com" || req.URL.Query().Get("page") != fmt.Sprint(calls) {
					t.Fatalf("unexpected pagination or redirect to %s", req.URL)
				}
				response := imageUpdateResponse(test.status, test.body)
				response.Header.Set("Location", "https://untrusted.invalid")
				return response, nil
			})
			results, err := checkImageUpdates(context.Background(), path, transport)
			if err != nil || calls != test.wantCalls || len(results) != 1 || results[0].Status != test.wantStatus ||
				!strings.Contains(results[0].Reason, test.wantReason) {
				t.Fatalf("unexpected request count or result: %d, %+v, %v", calls, results, err)
			}
		})
	}
	t.Run("total request limit", func(t *testing.T) {
		var compose strings.Builder
		compose.WriteString("services:\n")
		for i, name := range officialImageNames {
			fmt.Fprintf(&compose, "  service%02d: {image: %s:1.2.3}\n", i, name)
		}
		path := writeImageUpdateFixture(t, compose.String())
		calls := 0
		transport := imageUpdateTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return imageUpdateResponse(http.StatusOK, `{"results":[]}`), nil
		})
		results, err := checkImageUpdates(context.Background(), path, transport)
		if err != nil || calls != imageTagRequests || len(results) <= imageTagRequests ||
			results[imageTagRequests].Status != "lookup_failed" {
			t.Fatalf("unexpected request count or result: %d, %+v, %v", calls, results, err)
		}
	})
}

func writeImageUpdateFixture(t *testing.T, compose string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(path, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func imageUpdateResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
