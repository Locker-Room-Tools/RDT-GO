package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestComposeCleanupPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"FILEBEAT_ELASTICSEARCH_USER", "FILEBEAT_ELASTICSEARCH_PASSWORD"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	writeTUIFile(t, "compose.yaml", "services:\n  reader:\n    image: alpine\n    volumes: ['./filebeat/logs:/logs:ro']\n")
	const preExisting = "FILEBEAT_ELASTICSEARCH_USER=existing-user\n"
	writeTUIFile(t, ".env", preExisting)

	invoke := func(args ...string) {
		t.Helper()
		if err := run(args, strings.NewReader(""), io.Discard); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	preview := func(files ...string) string {
		t.Helper()
		var output bytes.Buffer
		if err := run(append([]string{"compose", "cleanup-preview"}, files...), strings.NewReader(""), &output); err != nil {
			t.Fatal(err)
		}
		return output.String()
	}
	catalog := []string{"-f", "compose.yaml", "-f", "override.yaml"}
	invoke("add", "filebeat", "--base", "compose.yaml", "-f", "override.yaml",
		"--set", "elasticsearch_url=http://elasticsearch:9200")
	invoke(append([]string{"compose", "env", "--generate", "FILEBEAT_ELASTICSEARCH_PASSWORD"}, catalog...)...)
	invoke(append([]string{"compose", "env", "--write-example"}, catalog...)...)
	writeTUIFile(t, ".env.example", "FILEBEAT_ELASTICSEARCH_USER=edited\n")
	writeTUIFile(t, "filebeat/untracked.yml", "untracked")
	if got := preview(catalog...); !strings.Contains(got, "No cleanup candidates") {
		t.Fatalf("active service returned candidates: %s", got)
	}

	invoke("remove", "filebeat", "--base", "compose.yaml", "-f", "override.yaml")
	if got := preview("-f", "override.yaml"); !strings.Contains(got, "No cleanup candidates") {
		t.Fatalf("incomplete scope returned candidates: %s", got)
	}
	var out bytes.Buffer
	if err := run(append([]string{"--json", "compose", "cleanup-preview"}, catalog...), strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, `"files":["filebeat/filebeat.yml"]`) ||
		!strings.Contains(text, `"environment":[{"file":".env","name":"FILEBEAT_ELASTICSEARCH_PASSWORD"}]`) {
		t.Fatalf("unexpected cleanup preview: %s", text)
	}

	data, err := os.ReadFile(".env")
	if err != nil || !bytes.HasPrefix(data, []byte(preExisting)) {
		t.Fatalf("original environment entry was changed: %v", err)
	}
	password := strings.TrimSpace(strings.TrimPrefix(string(data), preExisting+"FILEBEAT_ELASTICSEARCH_PASSWORD="))
	if password == "" || strings.Contains(text, password) {
		t.Fatal("preview exposed an environment value")
	}
	for _, path := range []string{"filebeat/filebeat.yml", "filebeat/logs/example.log", "filebeat/untracked.yml", ".env.example"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cleanup preview or plain removal changed %q: %v", path, err)
		}
	}
	override, err := os.ReadFile("override.yaml")
	if err != nil || !bytes.Contains(override, []byte("filebeat-data:")) {
		t.Fatalf("named volume was changed: %v", err)
	}

	writeTUIFile(t, "filebeat/filebeat.yml", "an edited configuration")
	writeTUIFile(t, ".env", string(data)+"OTHER=${FILEBEAT_ELASTICSEARCH_PASSWORD}\n")
	if got := preview(catalog...); !strings.Contains(got, "No cleanup candidates") {
		t.Fatalf("modified file or shared variable was proposed: %s", got)
	}

	writeTUIFile(t, "compose.yaml", "services:\n  reader:\n    image: alpine\n    volumes: ['${SOURCE}:/logs']\n")
	if err := run(append([]string{"compose", "cleanup-preview"}, catalog...), strings.NewReader(""), io.Discard); err == nil ||
		!strings.Contains(err.Error(), "dynamic Compose paths") {
		t.Fatalf("expected unresolved paths to prevent a preview, got %v", err)
	}
}
