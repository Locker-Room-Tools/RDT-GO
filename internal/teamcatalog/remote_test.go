package teamcatalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rdt/internal/preset"
)

var (
	firstRevision   = strings.Repeat("a", 40)
	secondRevision  = strings.Repeat("b", 40)
	invalidRevision = strings.Repeat("c", 40)
)

type zipMember struct {
	name string
	data string
	mode fs.FileMode
}

func testZIP(t *testing.T, members ...zipMember) []byte {
	t.Helper()
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, file := range members {
		header := zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(file.mode)
		entry, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(file.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func testCatalogZIP(t *testing.T, revision, image string) []byte {
	t.Helper()
	return testZIP(t,
		zipMember{name: revisionFile, data: revision + "\n"},
		zipMember{name: "presets/team-db/preset.yaml", data: "format_version: 1\nid: team-db\ncategory: database\ncompose: compose.yaml.tmpl\n"},
		zipMember{name: "presets/team-db/compose.yaml.tmpl", data: "services:\n  team-db:\n    image: " + image + "\n"},
	)
}

func digestOf(archive []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(archive))
}

func useTemporaryConfig(t *testing.T) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("APPDATA", base)
}

func assertActiveSnapshot(t *testing.T, name, revision, digest, image string) Entry {
	t.Helper()
	entry, err := Get(name)
	if err != nil || entry.Remote == nil || entry.Remote.Revision != revision || entry.Remote.SHA256 != digest {
		t.Fatalf("Get(%q) = %+v, %v", name, entry, err)
	}
	id, dir, err := Resolve(name+"/team-db", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := preset.Render(id, dir, nil)
	if err != nil || !bytes.Contains(result.Compose, []byte(image)) {
		t.Fatalf("rendered pinned catalog = %s, %v", result.Compose, err)
	}
	return entry
}

func TestRemoteCatalogRotationAndOfflineRollback(t *testing.T) {
	useTemporaryConfig(t)
	first := testCatalogZIP(t, firstRevision, "example/team-db:1")
	second := testCatalogZIP(t, secondRevision, "example/team-db:2")
	invalid := testCatalogZIP(t, firstRevision, "example/team-db:incorrect-revision")
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/archive/" + firstRevision + ".zip":
			_, _ = w.Write(first)
		case "/archive/" + secondRevision + ".zip":
			_, _ = w.Write(second)
		case "/archive/" + invalidRevision + ".zip":
			_, _ = w.Write(invalid)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	catalogs := remoteCatalogs{client: server.Client()}
	ctx := t.Context()
	pin := Pin{URL: server.URL + "/archive", Revision: firstRevision, SHA256: digestOf(first)}
	wrongPin := pin
	wrongPin.SHA256 = strings.Repeat("0", 64)
	if _, err := catalogs.add(ctx, "team", wrongPin); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("add with wrong SHA-256 = %v", err)
	}
	if _, err := Get("team"); err == nil {
		t.Fatal("failed download registered a catalog")
	}
	if _, err := catalogs.add(ctx, "team", pin); err != nil {
		t.Fatal(err)
	}
	initial := assertActiveSnapshot(t, "team", firstRevision, pin.SHA256, "example/team-db:1")
	if _, err := catalogs.update(ctx, "team", secondRevision, pin.SHA256); err == nil {
		t.Fatal("updated the revision with a digest for different content")
	}
	if _, err := catalogs.update(ctx, "team", invalidRevision, digestOf(invalid)); err == nil || !strings.Contains(err.Error(), "revision marker") {
		t.Fatalf("update with mismatched revision marker = %v", err)
	}
	assertActiveSnapshot(t, "team", firstRevision, pin.SHA256, "example/team-db:1")
	updated, err := catalogs.update(ctx, "team", secondRevision, digestOf(second))
	if err != nil {
		t.Fatal(err)
	}
	if initial.Path == updated.Path {
		t.Fatal("rotation overwrote the first snapshot")
	}
	server.Close()
	before := requests.Load()
	assertActiveSnapshot(t, "team", secondRevision, digestOf(second), "example/team-db:2")
	if _, err := catalogs.update(ctx, "team", "", ""); err != nil {
		t.Fatalf("verify current pin offline: %v", err)
	}
	if _, err := catalogs.update(ctx, "team", firstRevision, pin.SHA256); err != nil {
		t.Fatalf("roll back offline: %v", err)
	}
	rolledBack := assertActiveSnapshot(t, "team", firstRevision, pin.SHA256, "example/team-db:1")
	if rolledBack.Path != initial.Path || requests.Load() != before {
		t.Fatal("offline rollback did not reuse the original snapshot")
	}
	dir, err := Directory()
	if err != nil {
		t.Fatal(err)
	}
	snapshots, err := os.ReadDir(filepath.Dir(snapshotPath(dir, pin.SHA256)))
	if err != nil || len(snapshots) != 2 {
		t.Fatalf("cache should contain only the two verified snapshots: %v, %v", snapshots, err)
	}
}

func TestRemoteCatalogUpdateRespectsRegistrationChanges(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replace=%t", replace), func(t *testing.T) {
			useTemporaryConfig(t)
			dir, err := Directory()
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "team.json")
			first := testCatalogZIP(t, firstRevision, "example/team-db:1")
			second := testCatalogZIP(t, secondRevision, "example/team-db:2")
			replacement := Entry{Name: "team", Path: t.TempDir()}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/"+firstRevision+".zip" {
					_, _ = w.Write(first)
					return
				}
				// Simulate a manual configuration change while the new pin is downloading.
				if err := os.Remove(path); err != nil {
					t.Error(err)
				}
				if replace {
					staged, err := stageEntry(dir, replacement)
					if err != nil {
						t.Error(err)
					} else if err := os.Rename(staged, path); err != nil {
						t.Error(err)
					}
				}
				_, _ = w.Write(second)
			}))
			defer server.Close()
			catalogs := remoteCatalogs{client: server.Client()}
			pin := Pin{URL: server.URL, Revision: firstRevision, SHA256: digestOf(first)}
			if _, err := catalogs.add(t.Context(), "team", pin); err != nil {
				t.Fatal(err)
			}
			if _, err := catalogs.update(t.Context(), "team", secondRevision, digestOf(second)); err == nil {
				t.Fatal("activated a stale update")
			}
			if replace {
				if got, err := Get("team"); err != nil || got != replacement {
					t.Fatalf("lost replacement registration: %+v, %v", got, err)
				}
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("expected registration to remain deleted, got %v", err)
			}
		})
	}
}

func TestRemoteCatalogConcurrentUpdates(t *testing.T) {
	useTemporaryConfig(t)
	first := testCatalogZIP(t, firstRevision, "example/team-db:1")
	second := testCatalogZIP(t, secondRevision, "example/team-db:2")
	var requests atomic.Int32
	requested := make(chan struct{}, 2)
	release := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + firstRevision + ".zip":
			_, _ = w.Write(first)
		case "/" + secondRevision + ".zip":
			requests.Add(1)
			requested <- struct{}{}
			select {
			case <-release:
				_, _ = w.Write(second)
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	catalogs := remoteCatalogs{client: server.Client()}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pin := Pin{URL: server.URL, Revision: firstRevision, SHA256: digestOf(first)}
	if _, err := catalogs.add(ctx, "team", pin); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := catalogs.update(ctx, "team", secondRevision, digestOf(second))
			finished <- err
		}()
	}
	select {
	case <-requested:
	case err := <-finished:
		t.Fatalf("update returned before downloading new revision: %v", err)
	}
	assertActiveSnapshot(t, "team", firstRevision, pin.SHA256, "example/team-db:1")
	close(release)
	for range 2 {
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
	assertActiveSnapshot(t, "team", secondRevision, digestOf(second), "example/team-db:2")
	if count := requests.Load(); count != 1 {
		t.Fatalf("same pin downloaded %d times during concurrent update", count)
	}
}

func TestRemoteCatalogRemovalWaitsForUpdate(t *testing.T) {
	useTemporaryConfig(t)
	first := testCatalogZIP(t, firstRevision, "example/team-db:1")
	second := testCatalogZIP(t, secondRevision, "example/team-db:2")
	updating := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + firstRevision + ".zip":
			_, _ = w.Write(first)
		case "/" + secondRevision + ".zip":
			close(updating)
			select {
			case <-release:
				_, _ = w.Write(second)
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	catalogs := remoteCatalogs{client: server.Client()}
	pin := Pin{URL: server.URL, Revision: firstRevision, SHA256: digestOf(first)}
	initial, err := catalogs.add(ctx, "team", pin)
	if err != nil {
		t.Fatal(err)
	}
	updated := make(chan error, 1)
	go func() {
		_, err := catalogs.update(ctx, "team", secondRevision, digestOf(second))
		updated <- err
	}()
	select {
	case <-updating:
	case err := <-updated:
		t.Fatalf("update returned before downloading the next pin: %v", err)
	}

	blocked, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if err := Remove(blocked, "team"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("remove while update held the lock = %v, want deadline exceeded", err)
	}
	assertActiveSnapshot(t, "team", firstRevision, pin.SHA256, "example/team-db:1")
	removed := make(chan error, 1)
	go func() { removed <- Remove(ctx, "team") }()
	close(release)
	if err := <-updated; err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if entries, err := List(); err != nil || len(entries) != 0 {
		t.Fatalf("update and remove left a registration: %v, %v", entries, err)
	}
	if err := checkSnapshot(filepath.Dir(initial.Path), pin); err != nil {
		t.Fatalf("remove affected the old snapshot: %v", err)
	}
	dir, err := Directory()
	if err != nil {
		t.Fatal(err)
	}
	pin.Revision, pin.SHA256 = secondRevision, digestOf(second)
	if err := checkSnapshot(snapshotPath(dir, pin.SHA256), pin); err != nil {
		t.Fatalf("remove affected the newly verified snapshot: %v", err)
	}
}

func TestRemoteCatalogCacheRejectsTampering(t *testing.T) {
	tests := map[string]func(*testing.T, Entry){
		"changed template": func(t *testing.T, entry Entry) {
			path := filepath.Join(entry.Path, "team-db", "compose.yaml.tmpl")
			if err := os.WriteFile(path, []byte("services:\n  team-db:\n    image: example/team-db:9\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"extra file": func(t *testing.T, entry Entry) {
			if err := os.WriteFile(filepath.Join(entry.Path, "extra"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"missing file": func(t *testing.T, entry Entry) {
			if err := os.Remove(filepath.Join(entry.Path, "team-db", "compose.yaml.tmpl")); err != nil {
				t.Fatal(err)
			}
		},
		"symbolic link": func(t *testing.T, entry Entry) {
			path := filepath.Join(entry.Path, "team-db", "compose.yaml.tmpl")
			outside := filepath.Join(t.TempDir(), "outside")
			if err := os.Rename(path, outside); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, path); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		},
		"modified archive": func(t *testing.T, entry Entry) {
			file := filepath.Join(filepath.Dir(entry.Path), snapshotArchive)
			if err := os.WriteFile(file, []byte("replacement"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, tamper := range tests {
		t.Run(name, func(t *testing.T) {
			useTemporaryConfig(t)
			archive := testCatalogZIP(t, firstRevision, "example/team-db:1")
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(archive)
			}))
			defer server.Close()
			catalogs := remoteCatalogs{client: server.Client()}
			entry, err := catalogs.add(t.Context(), "team", Pin{
				URL: server.URL, Revision: firstRevision, SHA256: digestOf(archive),
			})
			if err != nil {
				t.Fatal(err)
			}
			server.Close()
			tamper(t, entry)
			if _, err := catalogs.update(t.Context(), "team", "", ""); err == nil {
				t.Fatal("tampered snapshot passed offline verification")
			}
			if _, _, err := Resolve("team/team-db", ""); err == nil {
				t.Fatal("tampered snapshot passed resolution verification")
			}
		})
	}
}

func TestRemoteArchiveRejectsInvalidMembers(t *testing.T) {
	validMarker := zipMember{name: revisionFile, data: firstRevision + "\n"}
	tests := map[string][]zipMember{
		"parent path":       {{name: "presets/../escape"}},
		"absolute path":     {{name: "/presets/absolute"}},
		"Windows separator": {{name: `presets\escape`}},
		"Windows device":    {{name: "presets/Nul.yaml"}},
		"symbolic link":     {{name: "presets/link", mode: fs.ModeSymlink | 0o777, data: "/outside"}},
		"link with slash":   {{name: "presets/link/", mode: fs.ModeSymlink | 0o777}},
		"device":            {{name: "presets/pipe", mode: fs.ModeNamedPipe}},
		"executable":        {{name: "presets/setup.sh", mode: 0o755}},
		"duplicate path":    {{name: "presets/file"}, {name: "presets/file"}},
		"case collision":    {{name: "presets/Dir/file"}, {name: "presets/dir"}},
		"outside layout":    {{name: "unused.txt"}},
	}
	for name, extra := range tests {
		t.Run(name, func(t *testing.T) {
			archive := testZIP(t, append([]zipMember{validMarker}, extra...)...)
			if err := extractArchive(t.TempDir(), archive, firstRevision); err == nil {
				t.Fatal("invalid ZIP member accepted")
			}
		})
	}
}

func TestRemoteArchiveRejectsOversizeExpansion(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	if _, err := writer.CreateRaw(&zip.FileHeader{
		Name: "presets/too-large", Method: zip.Store,
		CompressedSize64: 0, UncompressedSize64: maxExtractBytes + 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readArchive(archive.Bytes()); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("read catalog ZIP with oversized entry = %v", err)
	}
}

func TestRemoteDownloadRejectsInvalidTransportAndOversize(t *testing.T) {
	var redirected atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/redirect/"):
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/declared/"):
			w.Header().Set("Content-Length", fmt.Sprint(maxArchiveBytes+1))
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, "/stream/"):
			w.(http.Flusher).Flush()
			chunk := make([]byte, 32<<10)
			for range maxArchiveBytes/len(chunk) + 1 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		case strings.HasPrefix(r.URL.Path, "/encoded/"):
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(http.StatusOK)
		default:
			redirected.Store(true)
		}
	}))
	defer server.Close()
	tests := []struct{ url, message string }{
		{server.URL + "/redirect", "redirected"},
		{server.URL + "/declared", "exceeds"},
		{server.URL + "/stream", "exceeds"},
		{server.URL + "/encoded", "encoding"},
		{strings.Replace(server.URL, "https://", "http://", 1), "credential-free HTTPS"},
		{strings.Replace(server.URL, "https://", "https://user:secret@", 1), "credential-free HTTPS"},
		{server.URL + "?key=secret", "credential-free HTTPS"},
		{server.URL + "#secret", "credential-free HTTPS"},
	}
	for _, test := range tests {
		pin := Pin{URL: test.url, Revision: firstRevision, SHA256: strings.Repeat("0", 64)}
		_, err := downloadArchive(t.Context(), server.Client(), pin)
		if err == nil || !strings.Contains(err.Error(), test.message) || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a safe error containing %q, got %v", test.message, err)
		}
	}
	if redirected.Load() {
		t.Fatal("download followed a redirect")
	}
}
