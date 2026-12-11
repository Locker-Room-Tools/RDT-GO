package preset

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInitRejectsInvalidIDsAndCatalogPaths(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "presets")
	if err := os.Mkdir(catalog, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", ".", "..", "../escaped", "nested/child", `nested\child`, "Uppercase", "1-start", "bad_name", "é"} {
		if _, err := Init(id, catalog); err == nil {
			t.Errorf("Init(%q) succeeded", id)
		}
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", file, filepath.Join(dir, "missing")} {
		if _, err := Init("starter", path); err == nil {
			t.Errorf("Init with catalog %q succeeded", path)
		}
	}
	if entries, err := os.ReadDir(catalog); err != nil || len(entries) != 0 {
		t.Fatalf("catalog entries = %v, %v, want empty catalog", entries, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "escaped")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("escaped path status = %v, want absence", err)
	}
}

func TestInitPreservesExistingTargets(t *testing.T) {
	catalog := t.TempDir()
	for _, kind := range []string{"directory", "empty-directory", "file", "symlink", "dangling-link"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(catalog, kind)
			marker := path
			switch kind {
			case "directory", "empty-directory":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
				marker = filepath.Join(path, "preset.yaml")
				if kind == "empty-directory" {
					marker = ""
				}
			case "symlink", "dangling-link":
				destination := t.TempDir()
				if kind == "dangling-link" {
					destination = filepath.Join(destination, "missing")
					marker = ""
				} else {
					marker = filepath.Join(destination, "preset.yaml")
				}
				if err := os.Symlink(destination, path); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}
			}
			if marker != "" {
				if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Init(kind, catalog); !errors.Is(err, os.ErrExist) {
				t.Fatalf("Init on existing %s = %v, want existence error", kind, err)
			}
			if after, err := os.Lstat(path); err != nil || !os.SameFile(before, after) {
				t.Fatalf("target changed: %v, %v", after, err)
			}
			if marker != "" {
				if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
					t.Fatalf("existing data = %q, %v", data, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(path, "compose.yaml.tmpl")); err == nil {
				t.Fatal("created a template under an existing target")
			}
		})
	}
	if matches, err := filepath.Glob(filepath.Join(catalog, ".rdt-preset-*")); err != nil || len(matches) != 0 {
		t.Fatalf("collision left staging entries: %q, %v", matches, err)
	}
}

func TestInitRejectsSymlinkCatalog(t *testing.T) {
	destination := t.TempDir()
	catalog := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(destination, catalog); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := Init("starter", catalog+string(filepath.Separator)); err == nil {
		t.Fatal("Init accepted a catalog symlink")
	}
	if entries, err := os.ReadDir(destination); err != nil || len(entries) != 0 {
		t.Fatalf("symlink destination entries = %v, %v, want empty directory", entries, err)
	}
}

func TestCreateStarterRollsBackAfterFileCreation(t *testing.T) {
	catalog := t.TempDir()
	root, err := os.OpenRoot(catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	files := []starterFile{
		{name: "compose.yaml.tmpl", content: "first write"},
		{name: "compose.yaml.tmpl", content: "collision"},
	}
	if err := createStarter(root, "starter", files); !errors.Is(err, os.ErrExist) {
		t.Fatalf("createStarter = %v, want existence error", err)
	}
	if entries, err := os.ReadDir(catalog); err != nil || len(entries) != 0 {
		t.Fatalf("write failure left catalog entries: %v, %v", entries, err)
	}
	if _, err := Init("starter", catalog); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
}

func TestCreateStarterCleanupPreservesSubstitutedStage(t *testing.T) {
	for _, replacement := range []string{"file", "directory"} {
		t.Run(replacement, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			const name = ".rdt-preset-stage"
			if err := root.Mkdir(name, 0o700); err != nil {
				t.Fatal(err)
			}
			original, err := root.Lstat(name)
			if err != nil {
				t.Fatal(err)
			}
			if err := root.Rename(name, "moved-stage"); err != nil {
				t.Fatal(err)
			}
			if replacement == "file" {
				err = root.WriteFile(name, []byte("keep"), 0o600)
			} else {
				err = root.Mkdir(name, 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := cleanupStarterStage(root, name, original); err != nil {
				t.Fatal(err)
			}
			current, err := root.Lstat(name)
			if err != nil || current.IsDir() != (replacement == "directory") || os.SameFile(current, original) {
				t.Fatalf("replacement stage changed: %v, %v", current, err)
			}
			if moved, err := root.Lstat("moved-stage"); err != nil || !os.SameFile(moved, original) {
				t.Fatalf("moved stage changed: %v, %v", moved, err)
			}
			if replacement == "file" {
				parent, err := root.Open(".")
				if err != nil {
					t.Fatal(err)
				}
				defer parent.Close()
				if err := removeStarterDirectory(parent, name, original); err == nil {
					t.Fatal("directory removal accepted a substituted file")
				}
				if data, err := root.ReadFile(name); err != nil || string(data) != "keep" {
					t.Fatalf("replacement file changed: %q, %v", data, err)
				}
			}
		})
	}
}
