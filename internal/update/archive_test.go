package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type archiveEntry struct {
	name, content string
	mode          os.FileMode
}

func releaseArchive(t *testing.T, name string, entries []archiveEntry) []byte {
	t.Helper()
	stem := strings.TrimSuffix(strings.TrimSuffix(name, ".zip"), ".tar.gz")
	var buffer bytes.Buffer
	if strings.HasSuffix(name, ".zip") {
		writer := zip.NewWriter(&buffer)
		if _, err := writer.Create(stem + "/"); err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			header := &zip.FileHeader{Name: stem + "/" + entry.name}
			header.SetMode(entry.mode | 0755)
			member, err := writer.CreateHeader(header)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(member, entry.content); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gzipWriter := gzip.NewWriter(&buffer)
		writer := tar.NewWriter(gzipWriter)
		if err := writer.WriteHeader(&tar.Header{Name: stem + "/", Mode: 0755, Typeflag: tar.TypeDir}); err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			header := &tar.Header{Name: stem + "/" + entry.name, Mode: 0755, Size: int64(len(entry.content)), Typeflag: tar.TypeReg}
			if entry.mode == os.ModeSymlink {
				header.Size, header.Typeflag, header.Linkname = 0, tar.TypeSymlink, "rdt"
			}
			if err := writer.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(writer, entry.content); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gzipWriter.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return buffer.Bytes()
}

func TestExtract(t *testing.T) {
	for _, extension := range []string{".zip", ".tar.gz"} {
		t.Run(extension, func(t *testing.T) {
			cli, companion := "rdt", "rdt-mcp"
			if extension == ".zip" {
				cli, companion = cli+".exe", companion+".exe"
			}
			for _, tt := range []struct {
				label, message string
				entries        []archiveEntry
			}{
				{"only selected executable is staged", "", []archiveEntry{{name: cli, content: "binary"}, {name: companion, content: "mcp"}, {name: "LICENSE", content: "license"}}},
				{"missing executable", "missing", []archiveEntry{{name: companion, content: "mcp"}}},
				{"empty executable", "empty executable", []archiveEntry{{name: cli}}},
				{"path traversal", "archive entry", []archiveEntry{{name: "../" + cli, content: "bad"}}},
				{"unrecognized member", "archive entry", []archiveEntry{{name: "config.yaml", content: "bad"}}},
				{"unsafe member", "archive entry", []archiveEntry{{name: cli, mode: os.ModeSymlink}}},
				{"duplicate member", "duplicate", []archiveEntry{{name: cli, content: "one"}, {name: cli, content: "two"}}},
			} {
				t.Run(tt.label, func(t *testing.T) {
					name := "rdt-v1.2.3-platform" + extension
					stage := t.TempDir()
					path := filepath.Join(stage, name)
					writeTestFile(t, path, releaseArchive(t, name, tt.entries))
					err := extract(path, name, []string{cli})
					if tt.message != "" {
						if err == nil || !strings.Contains(err.Error(), tt.message) {
							t.Fatalf("extract error = %v, want %q", err, tt.message)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					checkFile(t, filepath.Join(stage, cli), "binary")
					checkMissing(t, filepath.Join(stage, companion))
					checkMissing(t, filepath.Join(stage, "LICENSE"))
				})
			}
			t.Run("corrupt archive", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "corrupt"+extension)
				writeTestFile(t, path, []byte("not an archive"))
				if err := extract(path, filepath.Base(path), []string{cli}); err == nil {
					t.Fatal("extract accepted a corrupt archive")
				}
			})
		})
	}
}

func writeTestFile(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(path, contents, 0755); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Fatalf("%s = %q, %v; want %q", path, content, err, want)
	}
}

func checkMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, got %v", path, err)
	}
}
