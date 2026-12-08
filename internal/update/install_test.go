package update

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPortableUpdate(t *testing.T) {
	const oldTag, newTag = "v1.0.0", "v1.1.0"
	ext, platforms := platforms(runtime.GOOS, runtime.GOARCH)
	if len(platforms) == 0 {
		t.Skip("no release archive for this platform")
	}
	names := executableNames(runtime.GOOS)
	cli := names[len(names)-1]
	sources := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags", "-X rdt/internal/version.Value="+oldTag,
		"-o", sources+string(filepath.Separator), "./cmd/rdt", "./cmd/rdt-mcp", "./cmd/rdt-grpc")
	build.Dir = "../.."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build portable test programs: %v\n%s", err, output)
	}

	newName := "rdt-" + newTag + "-" + platforms[0] + ext
	entries := make([]archiveEntry, 0, len(names))
	for _, name := range names {
		entries = append(entries, archiveEntry{name: name, content: "updated " + name})
	}
	payload := releaseArchive(t, newName, entries)
	for _, tt := range []struct {
		label, failure string
		rawArchive     bool
		companions     []string
		successive     bool
		foreignBackup  bool
	}{
		{label: "update installed companions in a custom bin directory", companions: names[:2]},
		{label: "update original extracted archive without adding optional programs", rawArchive: true},
		{label: "retain the immediately previous version across successive updates", successive: true},
		{label: "warn about an old backup with unexpected contents", foreignBackup: true},
		{label: "leave verified original files on mismatch", failure: "archive digest"},
		{label: "require the release checksum even when GitHub digest matches", failure: "manifest checksum"},
		{label: "leave original files on download interruption", failure: "interrupted"},
		{label: "reject a malformed verified archive", failure: "bad archive"},
		{label: "reject an unrelated existing companion", failure: "unrelated"},
		{label: "reject an unrecognized portable layout", failure: "unknown layout"},
		{label: "respect the shared installer lock", failure: "locked"},
		{label: "declined update does not download assets", failure: "deferred"},
		{label: "skipped update does not download assets", failure: "skipped"},
		{label: "detect a different executable after approval", failure: "changed during approval"},
		{label: "preserve a newer installation", failure: "newer"},
		{label: "preserve a build from source", failure: "dev"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			dir := absoluteTempDir(t)
			notices := []string{"rdt-LICENSE.txt", "rdt-THIRD-PARTY-NOTICES.txt"}
			if tt.rawArchive {
				dir = filepath.Join(dir, "rdt-"+oldTag+"-"+platforms[0])
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
				notices = []string{"LICENSE", "THIRD-PARTY-NOTICES.txt"}
			}
			executable := filepath.Join(dir, cli)
			for _, name := range append(append([]string{}, tt.companions...), cli) {
				copyTestFile(t, filepath.Join(sources, name), filepath.Join(dir, name))
			}
			userFiles := map[string]string{"compose.yaml": "services: {}", ".env": "RDT_CUSTOM=yes", "rdt.proto": "custom proto", "rdt.yaml": "user config"}
			if tt.failure != "unknown layout" {
				for _, notice := range notices {
					userFiles[notice] = "original notice"
				}
			}
			for name, content := range userFiles {
				writeTestFile(t, filepath.Join(dir, name), []byte(content))
			}
			oldBackup := filepath.Join(dir, backupPrefix+"200")
			if err := os.Mkdir(oldBackup, 0700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(oldBackup, cli), []byte("old backup"))
			foreign := filepath.Join(dir, backupPrefix+"100")
			if tt.foreignBackup {
				if err := os.Mkdir(foreign, 0700); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(foreign, cli), []byte("old backup with user files"))
				writeTestFile(t, filepath.Join(foreign, "user-data"), []byte("keep me"))
			}
			f := fakeRelease(newTag, newName, payload)
			client := f.client(t)
			stage := filepath.Join(dir, ".rdt-install")
			version := oldTag
			previousExecutable := filepath.Join(sources, cli)
			if tt.successive {
				const middleTag = "v1.0.1"
				middleExecutable := filepath.Join(t.TempDir(), cli)
				build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags", "-X rdt/internal/version.Value="+middleTag,
					"-o", middleExecutable, "./cmd/rdt")
				build.Dir = "../.."
				if output, err := build.CombinedOutput(); err != nil {
					t.Fatalf("build intermediate version: %v\n%s", err, output)
				}
				binary, err := os.ReadFile(middleExecutable)
				if err != nil {
					t.Fatal(err)
				}
				middleName := "rdt-" + middleTag + "-" + platforms[0] + ext
				middleArchive := releaseArchive(t, middleName, []archiveEntry{{name: cli, content: string(binary)}})
				middle := fakeRelease(middleTag, middleName, middleArchive)
				result, err := run(t.Context(), middle.client(t), executable, runtime.GOOS, runtime.GOARCH, version,
					func(Result) (Decision, error) { return Install, nil })
				if err != nil || result.Status != "updated" || result.BackupCleanupWarning != "" {
					t.Fatalf("intermediate update = %+v, %v", result, err)
				}
				checkSameFileContents(t, filepath.Join(result.Backup, cli), previousExecutable)
				checkMissing(t, oldBackup)
				oldBackup = result.Backup
				version = middleTag
				previousExecutable = middleExecutable
			}
			decision := Install
			var message string
			switch tt.failure {
			case "archive digest":
				f.release.Assets[0].Digest = "sha256:" + strings.Repeat("0", 64)
				message = "GitHub SHA-256 mismatch"
			case "manifest checksum":
				manifest := []byte(strings.Repeat("0", 64) + "  ./" + newName + "\n")
				f.release.Assets[1] = fakeAsset(newTag, "SHA256SUMS", manifest)
				f.bodies[f.release.Assets[1].URL] = manifest
				message = "SHA-256 mismatch"
			case "interrupted":
				original := client.Transport
				client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.String() == f.release.Assets[0].URL {
						return &http.Response{StatusCode: 200, Body: failedBody{}, ContentLength: -1}, nil
					}
					return original.RoundTrip(req)
				})
				message = "unexpected EOF"
			case "bad archive":
				f = fakeRelease(newTag, newName, []byte("valid digest, invalid archive"))
				client = f.client(t)
				message = "stage RDT executables"
			case "unrelated":
				path := filepath.Join(dir, names[0])
				writeTestFile(t, path, []byte("unrelated program"))
				message = "cannot identify"
			case "unknown layout":
				message = "cannot identify a portable RDT installation"
			case "locked":
				if err := os.Mkdir(stage, 0700); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(stage, "backup.txt"), []byte(filepath.Base(oldBackup)+"\n"))
				message = "acquire installation lock"
			case "deferred", "skipped":
				decision = Decision(tt.failure)
				original := client.Transport
				client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.String() != latestURL {
						t.Errorf("unexpected request before approval: %s", req.URL)
					}
					return original.RoundTrip(req)
				})
			case "changed during approval":
				message = "RDT changed during the update check"
			case "newer":
				version = "v2.0.0"
			case "dev":
				version = "dev"
				message = "install a stable RDT release first"
			}
			result, err := run(t.Context(), client, executable, runtime.GOOS, runtime.GOARCH, version, func(result Result) (Decision, error) {
				if result.InstalledVersion != version || result.LatestVersion != newTag || result.Asset != newName {
					t.Errorf("update offered for approval = %+v", result)
				}
				if tt.failure == "changed during approval" {
					if err := os.Rename(executable, filepath.Join(dir, "previous-rdt")); err != nil {
						t.Fatal(err)
					}
					copyTestFile(t, filepath.Join(sources, cli), executable)
				}
				return decision, nil
			})
			if message != "" {
				if err == nil || !strings.Contains(err.Error(), message) {
					t.Fatalf("update error = %v, want %q", err, message)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if tt.failure != "locked" {
				checkMissing(t, stage)
			} else {
				checkFile(t, filepath.Join(stage, "backup.txt"), filepath.Base(oldBackup)+"\n")
			}
			for name, want := range userFiles {
				checkFile(t, filepath.Join(dir, name), want)
			}
			if tt.failure != "" {
				checkSameFileContents(t, executable, filepath.Join(sources, cli))
				checkFile(t, filepath.Join(oldBackup, cli), "old backup")
				backups, err := filepath.Glob(filepath.Join(dir, ".rdt-backup-*"))
				if err != nil || len(backups) != 1 || backups[0] != oldBackup {
					t.Fatalf("unexpected backups: %v, %v", backups, err)
				}
				if tt.failure == "newer" && result.Status != "installed_version_is_newer" {
					t.Fatalf("newer result = %+v", result)
				}
				if decision != Install && result.Status != string(decision) {
					t.Fatalf("unapproved update result = %+v", result)
				}
				return
			}
			if result.Status != "updated" || filepath.Dir(result.Backup) != dir {
				t.Fatalf("update result = %+v", result)
			}
			checkMissing(t, oldBackup)
			if tt.foreignBackup {
				if !strings.Contains(result.BackupCleanupWarning, filepath.Base(foreign)) || !strings.Contains(result.BackupCleanupWarning, "unexpected entry") {
					t.Fatalf("cleanup warning = %q", result.BackupCleanupWarning)
				}
				checkFile(t, filepath.Join(foreign, cli), "old backup with user files")
				checkFile(t, filepath.Join(foreign, "user-data"), "keep me")
			} else if result.BackupCleanupWarning != "" {
				t.Fatalf("unexpected cleanup warning: %q", result.BackupCleanupWarning)
			}
			checkFile(t, executable, "updated "+cli)
			checkSameFileContents(t, filepath.Join(result.Backup, cli), previousExecutable)
			for _, name := range names[:len(names)-1] {
				if len(tt.companions) == 0 {
					checkMissing(t, filepath.Join(dir, name))
					checkMissing(t, filepath.Join(result.Backup, name))
				} else {
					checkFile(t, filepath.Join(dir, name), "updated "+name)
					checkSameFileContents(t, filepath.Join(result.Backup, name), filepath.Join(sources, name))
				}
			}
		})
	}
}

func TestPruneBackupsKeepsSymlinks(t *testing.T) {
	dir, target := t.TempDir(), t.TempDir()
	name := executableNames(runtime.GOOS)[2]
	executable := filepath.Join(target, name)
	writeTestFile(t, executable, []byte("keep me"))
	link := filepath.Join(dir, backupPrefix+"100")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a symlink: %v", err)
		}
		t.Fatal(err)
	}
	backup := filepath.Join(dir, backupPrefix+"200")
	if err := os.Mkdir(backup, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(executable, filepath.Join(backup, name)); err != nil {
		t.Fatal(err)
	}
	if err := pruneBackups(dir, "", runtime.GOOS); err == nil || !strings.Contains(err.Error(), filepath.Base(backup)) {
		t.Fatalf("cleanup error = %v", err)
	}
	checkFile(t, filepath.Join(link, name), "keep me")
	checkFile(t, filepath.Join(backup, name), "keep me")
}

func TestPortableDirectory(t *testing.T) {
	dir := absoluteTempDir(t)
	for _, marker := range []string{"rdt-LICENSE.txt", "rdt-THIRD-PARTY-NOTICES.txt"} {
		writeTestFile(t, filepath.Join(dir, marker), []byte("notice"))
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	program := filepath.Join(dir, "rdt"+ext)
	writeTestFile(t, program, []byte("test"))
	renamed := filepath.Join(dir, "custom-name"+ext)
	if _, err := portableDirectory(renamed, runtime.GOOS, runtime.GOARCH); err == nil || !strings.Contains(err.Error(), "original portable") {
		t.Fatalf("unexpected error for renamed program: %v", err)
	}
	if runtime.GOOS == "windows" {
		index := filepath.Join(dir, "LockerRoomTools.RDT_Microsoft.Winget.Source_8wekyb3d8bbwe.db")
		writeTestFile(t, index, fakeWinGetIndex(dir))
		if _, err := portableDirectory(program, runtime.GOOS, runtime.GOARCH); err == nil || !strings.Contains(err.Error(), "package manager") {
			t.Fatalf("unexpected WinGet result: %v", err)
		}
	} else {
		if !managedDirectory("/usr/local/bin", runtime.GOOS) || managedDirectory("/usr-local/bin", runtime.GOOS) {
			t.Fatal("package-manager directory matching did not respect path components")
		}
		link := filepath.Join(absoluteTempDir(t), "rdt")
		if err := os.Symlink(program, link); err != nil {
			t.Fatal(err)
		}
		if _, err := portableDirectory(link, runtime.GOOS, runtime.GOARCH); err == nil || !strings.Contains(err.Error(), "real installation path") {
			t.Fatalf("unexpected error for symlink: %v", err)
		}
	}
}

func TestWinGetIndexes(t *testing.T) {
	root := absoluteTempDir(t)
	dir := filepath.Join(root, "rdt")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "notes.db"), []byte("SQLite format 3\x00CREATE TABLE notes (path)"+dir))
	writeTestFile(t, filepath.Join(dir, "backup.db"), []byte("plain text that happens to say portable"))
	index := filepath.Join(root, "Package.Name_private-source.db")
	writeTestFile(t, index, fakeWinGetIndex(filepath.Join(root, "rdt-v1.2.3-windows-x86_64")))
	if winGetManagedDirectory(dir) {
		t.Fatal("unrelated databases were treated as ownership evidence")
	}
	writeTestFile(t, index, fakeWinGetIndex(strings.ToUpper(dir)))
	if !winGetManagedDirectory(dir) {
		t.Fatal("a WinGet portable archive installed from a custom source was missed")
	}
}

func fakeWinGetIndex(dir string) []byte {
	return []byte(`SQLite format 3` + "\x00" + `CREATE TABLE [portable] ([filepath] TEXT, [filetype] INTEGER, [sha256] BLOB, [symlinktarget] TEXT)` + filepath.Join(dir, "rdt.exe"))
}

func TestReplaceRollback(t *testing.T) {
	injected := errors.New("replacement denied")
	for _, tt := range []struct {
		name                               string
		movingOld, rollbackFails, identity bool
	}{
		{name: "restore all files after move of old binary fails", movingOld: true},
		{name: "restore all files after install of new binary fails"},
		{name: "recover original from backup when rollback fails", rollbackFails: true},
		{name: "stop when installation changes before replacing", identity: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, stage := t.TempDir(), t.TempDir()
			names := executableNames(runtime.GOOS)
			oldBackup := filepath.Join(dir, backupPrefix+"200")
			if err := os.Mkdir(oldBackup, 0700); err != nil {
				t.Fatal(err)
			}
			oldExecutable := filepath.Join(oldBackup, names[len(names)-1])
			writeTestFile(t, oldExecutable, []byte("older executable"))
			var programs []program
			for _, name := range names {
				path := filepath.Join(dir, name)
				writeTestFile(t, path, []byte("old "+name))
				writeTestFile(t, filepath.Join(stage, name), []byte("new "+name))
				info, err := executableInfo(path)
				if err != nil {
					t.Fatal(err)
				}
				programs = append(programs, program{name: name, info: info})
			}
			broken := names[1]
			if tt.identity {
				if err := os.Rename(filepath.Join(dir, broken), filepath.Join(dir, "moved-aside")); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(dir, broken), []byte("other RDT"))
			}
			backup, err := replace(dir, stage, programs, func(src, dst string) error {
				sourceDir, base := filepath.Dir(src), filepath.Base(src)
				if base == broken && (tt.movingOld && sourceDir == dir || !tt.movingOld && sourceDir == stage) {
					return injected
				}
				if tt.rollbackFails && base == names[0] && src == filepath.Join(dir, names[0]) && dst == filepath.Join(stage, names[0]) {
					return injected
				}
				return os.Rename(src, dst)
			})
			checkFile(t, oldExecutable, "older executable")
			if tt.identity {
				if err == nil || !strings.Contains(err.Error(), "changed during") || backup != "" {
					t.Fatalf("replace with changed identity = %q, %v", backup, err)
				}
				checkFile(t, filepath.Join(dir, broken), "other RDT")
				return
			}
			if !errors.Is(err, injected) {
				t.Fatalf("replace error = %v", err)
			}
			if tt.rollbackFails {
				if backup == "" || !strings.Contains(err.Error(), "rollback incomplete") {
					t.Fatalf("replace failed without backup: %q, %v", backup, err)
				}
				checkFile(t, filepath.Join(stage, "backup.txt"), filepath.Base(backup)+"\n")
				checkFile(t, filepath.Join(backup, names[0]), "old "+names[0])
				checkFile(t, filepath.Join(dir, names[0]), "new "+names[0])
			} else {
				if backup != "" {
					t.Fatalf("expected no remaining backup, got %q", backup)
				}
				checkFile(t, filepath.Join(dir, names[0]), "old "+names[0])
			}
			for _, name := range names[1:] {
				checkFile(t, filepath.Join(dir, name), "old "+name)
			}
		})
	}
}

func TestReplaceRunningExecutable(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("RDT_TEST_RUNNING_UPDATE"); dir != "" {
		info, err := executableInfo(self)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replace(dir, filepath.Join(dir, ".rdt-install"), []program{{name: filepath.Base(self), info: info}}, os.Rename); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := absoluteTempDir(t)
	stage := filepath.Join(dir, ".rdt-install")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	names := executableNames(runtime.GOOS)
	name := names[len(names)-1]
	program := filepath.Join(dir, name)
	copyTestFile(t, self, program)
	writeTestFile(t, filepath.Join(stage, name), []byte("new executable"))
	child := exec.CommandContext(t.Context(), program, "-test.run=^TestReplaceRunningExecutable$")
	child.Env = append(os.Environ(), "RDT_TEST_RUNNING_UPDATE="+dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("the running executable failed to replace itself: %v\n%s", err, out)
	}
	checkFile(t, program, "new executable")
	backup, err := filepath.Glob(filepath.Join(dir, ".rdt-backup-*", name))
	if err != nil || len(backup) != 1 {
		t.Fatalf("missing running executable backup: %v, %v", backup, err)
	}
	checkSameFileContents(t, backup[0], self)
}

func absoluteTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func copyTestFile(t *testing.T, src, dst string) {
	t.Helper()
	file, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	output, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, file)
	if err := errors.Join(copyErr, output.Close()); err != nil {
		t.Fatal(err)
	}
}

func checkSameFileContents(t *testing.T, path, wantPath string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s (%d bytes) differs from original %s (%d bytes)", path, len(got), wantPath, len(want))
	}
}
