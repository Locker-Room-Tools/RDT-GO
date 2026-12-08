package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type releaseFixture struct {
	release    release
	bodies     map[string][]byte
	downloaded []string
}

func fakeRelease(tag, name string, payload []byte) *releaseFixture {
	archive := fakeAsset(tag, name, payload)
	manifest := []byte(fmt.Sprintf("%x  ./%s\n", sha256.Sum256(payload), name))
	sums := fakeAsset(tag, "SHA256SUMS", manifest)
	return &releaseFixture{release: release{Tag: tag, Assets: []asset{archive, sums}},
		bodies: map[string][]byte{archive.URL: payload, sums.URL: manifest}}
}

func fakeAsset(tag, name string, body []byte) asset {
	return asset{Name: name, URL: downloadsURL + tag + "/" + name,
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(body)), Size: int64(len(body))}
}

func (f *releaseFixture) client(t *testing.T) *http.Client {
	t.Helper()
	client := newClient()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		url := req.URL.String()
		if url == latestURL {
			data, err := json.Marshal(f.release)
			if err != nil {
				t.Fatal(err)
			}
			return testResponse(200, data), nil
		}
		f.downloaded = append(f.downloaded, req.URL.Path)
		body, ok := f.bodies[url]
		if !ok {
			return testResponse(404, nil), nil
		}
		return testResponse(200, body), nil
	})
	return client
}

func testResponse(status int, content []byte) *http.Response {
	return &http.Response{StatusCode: status,
		Body: io.NopCloser(bytes.NewReader(content)), ContentLength: int64(len(content))}
}

func TestCheck(t *testing.T) {
	const tag = "v1.10.0"
	for _, tt := range []struct {
		name, goos, goarch, installedVersion, asset, status string
	}{
		{"linux amd64 numeric comparison", "linux", "amd64", "v1.9.9", "linux-amd64.tar.gz", "update_available"},
		{"linux arm64 no update", "linux", "arm64", tag, "linux-arm64.tar.gz", "up_to_date"},
		{"macOS amd64 no downgrade", "darwin", "amd64", "v1.11.0", "darwin-amd64.tar.gz", "installed_version_is_newer"},
		{"macOS arm64 dev build", "darwin", "arm64", "dev", "darwin-arm64.tar.gz", "unknown_installed_version"},
		{"current windows x64", "windows", "amd64", "v1.2.0", "windows-x86_64.zip", "update_available"},
		{"historic windows x64", "windows", "amd64", "v1.2.0", "windows-amd64.zip", "update_available"},
		{"windows arm64", "windows", "arm64", "v1.2.0", "windows-arm64.zip", "update_available"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			name := "rdt-" + tag + "-" + tt.asset
			f := fakeRelease(tag, name, []byte("archive"))
			result, err := run(t.Context(), f.client(t), "/nonexistent", tt.goos, tt.goarch, tt.installedVersion, nil)
			if err != nil || result.Status != tt.status || result.InstalledVersion != tt.installedVersion ||
				result.LatestVersion != tag || result.Asset != name || len(f.downloaded) != 0 {
				t.Fatalf("check = %+v, %v; downloads %v", result, err, f.downloaded)
			}
		})
	}
}

func TestCheckRejectsUnusableRelease(t *testing.T) {
	const name = "rdt-v1.2.3-linux-arm64.tar.gz"
	for _, tt := range []struct {
		name, goos, goarch, installed, message string
		change                                 func(*release)
	}{
		{"unsupported os", "freebsd", "arm64", "v1.0.0", "no portable archive", nil},
		{"unsupported arch", "linux", "386", "v1.0.0", "no portable archive", nil},
		{"missing platform asset", "linux", "amd64", "v1.0.0", "no portable archive", nil},
		{"prerelease", "linux", "arm64", "v1.0.0", "invalid stable", func(r *release) { r.Prerelease = true }},
		{"draft", "linux", "arm64", "v1.0.0", "invalid stable", func(r *release) { r.Draft = true }},
		{"malformed tag", "linux", "arm64", "v1.0.0", "invalid stable", func(r *release) { r.Tag = "v1.2.3-beta" }},
		{"overflowing tag", "linux", "arm64", "v1.0.0", "invalid stable", func(r *release) { r.Tag = "v18446744073709551616.0.0" }},
		{"mismatched tag", "linux", "arm64", "v1.0.0", "invalid release asset", func(r *release) {
			r.Assets[0].URL = downloadsURL + "v0.0.0/" + name
		}},
		{"untrusted asset URL", "linux", "arm64", "v1.0.0", "invalid release asset", func(r *release) {
			r.Assets[0].URL = "https://example.com/" + name
		}},
		{"duplicate asset", "linux", "arm64", "v1.0.0", "invalid release asset", func(r *release) {
			r.Assets = append(r.Assets, r.Assets[0])
		}},
		{"oversize archive", "linux", "arm64", "v1.0.0", "invalid release asset", func(r *release) {
			r.Assets[0].Size = maxArchive + 1
		}},
		{"invalid GitHub digest", "linux", "arm64", "v1.0.0", "invalid GitHub digest", func(r *release) {
			r.Assets[0].Digest = "sha256:ABCDEF"
		}},
		{"missing checksum", "linux", "arm64", "v1.0.0", "no SHA256SUMS", func(r *release) {
			r.Assets = r.Assets[:1]
		}},
		{"untrusted checksum", "linux", "arm64", "v1.0.0", "invalid release asset", func(r *release) {
			r.Assets[1].URL = "https://example.com/SHA256SUMS"
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := fakeRelease("v1.2.3", name, []byte("archive"))
			if tt.change != nil {
				tt.change(&f.release)
			}
			_, err := run(t.Context(), f.client(t), "", tt.goos, tt.goarch, tt.installed, nil)
			if err == nil || !strings.Contains(err.Error(), tt.message) || len(f.downloaded) != 0 {
				t.Fatalf("check error = %v; downloads %v", err, f.downloaded)
			}
		})
	}
}

func TestReleaseRedirect(t *testing.T) {
	original, _ := http.NewRequest(http.MethodGet, downloadsURL+"v1.2.3/foo.zip", nil)
	metadata, _ := http.NewRequest(http.MethodGet, latestURL, nil)
	for _, tt := range []struct {
		dest string
		from []*http.Request
		ok   bool
	}{
		{"https://release-assets.githubusercontent.com/asset?signature=secret", []*http.Request{original}, true},
		{"https://objects.githubusercontent.com/asset", []*http.Request{original}, true},
		{"https://github-releases.githubusercontent.com/asset", []*http.Request{original}, true},
		{"https://github.com/OtherRepo/asset", []*http.Request{original}, false},
		{"https://release-assets.githubusercontent.com.example.org/asset", []*http.Request{original}, false},
		{"http://release-assets.githubusercontent.com/asset", []*http.Request{original}, false},
		{"https://release-assets.githubusercontent.com/asset", []*http.Request{metadata}, false},
		{"https://release-assets.githubusercontent.com/asset", slices.Repeat([]*http.Request{original}, 5), false},
	} {
		req, _ := http.NewRequest(http.MethodGet, tt.dest, nil)
		if err := checkRedirect(req, tt.from); (err == nil) != tt.ok {
			t.Errorf("redirect to %s: %v", tt.dest, err)
		}
	}
}

func TestDownloadFailures(t *testing.T) {
	for _, tt := range []struct {
		name    string
		message string
		resp    *http.Response
	}{
		{"http error", "HTTP 503", testResponse(503, nil)},
		{"oversize content-length", "exceeds", testResponse(200, []byte("12345"))},
		{"oversize chunked", "exceeds", &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("12345")), ContentLength: -1}},
		{"partial body", "incomplete download", testResponse(200, []byte("12"))},
		{"interrupted body", "unexpected EOF", &http.Response{StatusCode: 200, Body: failedBody{}, ContentLength: -1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newClient()
			client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return tt.resp, nil })
			a := fakeAsset("v1.2.3", "archive", []byte("1234"))
			if _, err := a.download(t.Context(), client, io.Discard); err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("download error = %v, want %q", err, tt.message)
			}
		})
	}
}

type failedBody struct{}

func (failedBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (failedBody) Close() error             { return nil }

func TestLatestReleaseErrors(t *testing.T) {
	for _, tt := range []struct {
		body    string
		err     error
		message string
	}{
		{body: "{bad json", message: "read RDT release metadata"},
		{err: context.Canceled, message: "fetch the latest RDT release"},
	} {
		client := newClient()
		client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			if tt.err != nil {
				return nil, tt.err
			}
			return testResponse(200, []byte(tt.body)), nil
		})
		if _, _, err := latestRelease(t.Context(), client); err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Fatalf("release error = %v, want %q", err, tt.message)
		}
	}
}

func TestChecksumEntries(t *testing.T) {
	sum := strings.Repeat("AB", 32)
	valid := sum + " *./package.zip\r\n"
	for _, tt := range []struct {
		body, expected, message string
	}{
		{valid, strings.ToLower(sum), ""},
		{sum + " not-package.zip", "", "no entry"},
		{"abc  package.zip", "", "invalid"},
		{sum + "  package.zip extra", "", "invalid"},
		{valid + valid, "", "duplicate"},
	} {
		digest, err := checksum(tt.body, "package.zip")
		if tt.message == "" {
			if digest != tt.expected || err != nil {
				t.Fatalf("checksum = %q, %v", digest, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Fatalf("checksum error = %v, want %q", err, tt.message)
		}
	}
}
