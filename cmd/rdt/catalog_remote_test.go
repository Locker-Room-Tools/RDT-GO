package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestPinnedRemoteCatalogCLIPreviewsAndAddsOffline(t *testing.T) {
	isolateCatalogConfig(t)
	t.Chdir(t.TempDir())

	revision := strings.Repeat("a", 40)
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, file := range []struct{ name, data string }{
		{"catalog.revision", revision + "\n"},
		{"presets/team-db/preset.yaml", "format_version: 1\nid: team-db\ncategory: database\ncompose: compose.yaml.tmpl\n"},
		{"presets/team-db/compose.yaml.tmpl", "services:\n  team-db:\n    image: alpine:3\n"},
	} {
		entry, err := writer.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/catalog/"+revision+".zip" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(archive.Bytes())
	}))
	defer server.Close()
	originalClient := http.DefaultClient
	http.DefaultClient = server.Client()
	t.Cleanup(func() { http.DefaultClient = originalClient })

	digest := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	out := catalogCommand(t, "catalog", "add-remote", "company", "--url", server.URL+"/catalog", "--revision", revision, "--sha256", digest)
	if !strings.Contains(out, revision) || !strings.Contains(out, digest) {
		t.Fatalf("remote pin missing from registration result %q", out)
	}
	server.Close()

	requests, err := resolveCatalogRequests("", []add.PresetRequest{{ID: "company/team-db"}, {ID: "redis"}})
	if err != nil {
		t.Fatal(err)
	}
	if requests[0].SourceURL != server.URL+"/catalog" || requests[0].Revision != revision || requests[0].Integrity != digest || requests[0].CatalogDir == "" ||
		requests[1].Revision != "" || requests[1].Integrity != "" {
		t.Fatal("remote pin metadata must follow only the resolved registration")
	}

	catalogCommand(t, "catalog", "update", "company")
	catalogError(t, "set --revision and --sha256 together", "catalog", "update", "company", "--revision", revision)
	if out := catalogCommand(t, "add", "company/team-db", "--dry-run"); !strings.Contains(out, "image: alpine:3") {
		t.Fatalf("offline preview = %q", out)
	}
	catalogCommand(t, "add", "company/team-db")
	compose, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(compose, []byte("image: alpine:3")) {
		t.Fatalf("offline add wrote %s: %v", compose, err)
	}
	if out := catalogCommand(t, "catalog", "remove", "company"); !strings.Contains(out, `Removed catalog registration "company"`) {
		t.Fatalf("remote removal = %q", out)
	}
	catalogError(t, "not registered", "preset", "show", "company/team-db")
	catalogCommand(t, "catalog", "add-remote", "company", "--url", server.URL+"/catalog", "--revision", revision, "--sha256", digest)
	if after, err := os.ReadFile("compose.yaml"); err != nil || !bytes.Equal(after, compose) {
		t.Fatalf("removing the remote catalog changed the project: %s, %v", after, err)
	}
}
