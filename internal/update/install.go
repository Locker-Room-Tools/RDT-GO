package update

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const backupPrefix = ".rdt-backup-"

func executableNames(goos string) []string {
	if goos == "windows" {
		return []string{"rdt-mcp.exe", "rdt-grpc.exe", "rdt.exe"}
	}
	return []string{"rdt-mcp", "rdt-grpc", "rdt"}
}

func pathEqual(a, b string, windows bool) bool {
	if windows {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func managedDirectory(dir, goos string) bool {
	roots := []string{"/usr", "/opt/homebrew", "/opt/local", "/nix/store", "/snap", "/var/lib/flatpak",
		"/run/current-system", "/run/wrappers", "/home/linuxbrew/.linuxbrew"}
	windows := goos == "windows"
	if windows {
		roots = nil
		for _, name := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "SystemRoot", "ChocolateyInstall", "SCOOP", "SCOOP_GLOBAL"} {
			roots = append(roots, os.Getenv(name))
		}
		if value := os.Getenv("LOCALAPPDATA"); value != "" {
			roots = append(roots, filepath.Join(value, "Microsoft", "WinGet"), filepath.Join(value, "WinGet"))
		}
		if value := os.Getenv("USERPROFILE"); value != "" {
			roots = append(roots, filepath.Join(value, "scoop"))
		}
		return inAnyRoot(dir, roots, true) || winGetManagedDirectory(dir)
	} else if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".nix-profile"),
			filepath.Join(home, ".local", "share", "flatpak"),
			filepath.Join(home, ".linuxbrew"))
	}
	return inAnyRoot(dir, roots, false)
}

func inAnyRoot(dir string, roots []string, windows bool) bool {
	if windows {
		dir = strings.ToLower(dir)
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		root = filepath.Clean(root)
		if windows {
			root = strings.ToLower(root)
		}
		relative, err := filepath.Rel(root, dir)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func winGetManagedDirectory(dir string) bool {
	for _, location := range []string{dir, filepath.Dir(dir)} {
		entries, err := os.ReadDir(location)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), ".db") &&
				winGetIndexTracksDir(filepath.Join(location, entry.Name()), dir) {
				return true
			}
		}
	}
	return false
}

func winGetIndexTracksDir(index, dir string) bool {
	file, err := os.Open(index)
	if err != nil {
		return false
	}
	defer file.Close()

	// shortcut: the small WinGet index for this archive fits in 64 KiB, use a registry lookup if the WinGet layout changes.
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil || !strings.HasPrefix(string(data), "SQLite format 3\x00") {
		return false
	}
	content := strings.ToLower(string(data))
	for _, token := range []string{"create table", "portable", "filepath", "filetype", "sha256", "symlinktarget", strings.ToLower(dir + string(filepath.Separator))} {
		if !strings.Contains(content, token) {
			return false
		}
	}
	return true
}

func portableDirectory(executable, goos, goarch string) (string, error) {
	dir := filepath.Dir(executable)
	windows := goos == "windows"
	if !pathEqual(filepath.Base(executable), executableNames(goos)[2], windows) {
		return "", errors.New("use the original portable RDT executable to update")
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("resolve the running RDT executable: %w", err)
	}
	if !pathEqual(resolved, executable, windows) {
		return "", errors.New("run the portable RDT executable from its real installation path")
	}
	if managedDirectory(dir, goos) {
		return "", errors.New("update RDT through the package manager that installed it")
	}

	// The installers and original release archive use different notice filenames.
	names := []string{"rdt-LICENSE.txt", "rdt-THIRD-PARTY-NOTICES.txt"}
	_, supportedLayouts := platforms(goos, goarch)
	for _, platform := range supportedLayouts {
		name := filepath.Base(dir)
		if windows {
			name = strings.ToLower(name)
		}
		tag, prefix := strings.CutPrefix(name, "rdt-")
		tag, suffix := strings.CutSuffix(tag, "-"+platform)
		if _, stable := parseVersion(tag); prefix && suffix && stable {
			names = []string{"LICENSE", "THIRD-PARTY-NOTICES.txt"}
			break
		}
	}
	for _, name := range names {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return "", fmt.Errorf("cannot identify a portable RDT installation in %q: expected %s; use the original installation method", dir, name)
		}
	}
	return dir, nil
}

type program struct {
	name string
	info os.FileInfo
}

func executableInfo(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular RDT executable at %q", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	// Windows can defer resolving the file ID of path-based metadata until SameFile.
	snapshot, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !snapshot.Mode().IsRegular() || !os.SameFile(info, snapshot) {
		return nil, fmt.Errorf("RDT executable %q changed while reading its identity", path)
	}
	return snapshot, nil
}

func installedPrograms(dir, goos, goarch string) ([]program, error) {
	var programs []program
	names := executableNames(goos)
	for _, name := range names {
		path := filepath.Join(dir, name)
		info, err := executableInfo(path)
		if os.IsNotExist(err) && name != names[len(names)-1] {
			continue
		}
		if err != nil {
			return nil, err
		}
		build, err := buildinfo.ReadFile(path)
		if err != nil || build.Path != "rdt/cmd/"+strings.TrimSuffix(name, ".exe") || build.Main.Path != "rdt" {
			return nil, fmt.Errorf("cannot identify %q as an RDT executable", path)
		}
		for _, setting := range build.Settings {
			if (setting.Key == "GOOS" && setting.Value != goos) || (setting.Key == "GOARCH" && setting.Value != goarch) {
				return nil, fmt.Errorf("RDT executable %q does not match %s/%s", path, goos, goarch)
			}
		}
		programs = append(programs, program{name: name, info: info})
	}
	return programs, nil
}

func replace(dir, stage string, programs []program, rename func(string, string) error) (string, error) {
	for _, program := range programs {
		target := filepath.Join(dir, program.name)
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, program.info) {
			return "", fmt.Errorf("RDT executable %q changed during the update; retry from the current installation", target)
		}
	}
	backup, err := os.MkdirTemp(dir, backupPrefix)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(stage, "backup.txt"), []byte(filepath.Base(backup)+"\n"), 0600); err != nil {
		return "", errors.Join(err, os.Remove(backup))
	}

	var moved, replaced int
	for _, program := range programs {
		target := filepath.Join(dir, program.name)
		// Moving a running Windows image to a fresh name can succeed when overwrite and deletion cannot.
		if err = rename(target, filepath.Join(backup, program.name)); err != nil {
			err = fmt.Errorf("move %q to backup (close other RDT processes and retry): %w", target, err)
			break
		}
		moved++
		if err = rename(filepath.Join(stage, program.name), target); err != nil {
			err = fmt.Errorf("install %q: %w", target, err)
			break
		}
		replaced++
	}
	if err == nil {
		return backup, nil
	}

	var rollback error
	for index := moved - 1; index >= 0; index-- {
		name := programs[index].name
		target := filepath.Join(dir, name)
		if index < replaced {
			if failure := rename(target, filepath.Join(stage, name)); failure != nil {
				rollback = errors.Join(rollback, failure)
				continue
			}
		}
		rollback = errors.Join(rollback, rename(filepath.Join(backup, name), target))
	}
	if rollback != nil {
		return backup, errors.Join(err, fmt.Errorf("rollback incomplete; recover original executables from %q: %w", backup, rollback))
	}
	return "", errors.Join(err, os.Remove(backup))
}

func pruneBackups(dir, keep, goos string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("list older update backups in %q: %w", dir, err)
	}
	names := executableNames(goos)
	var failures error
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == filepath.Base(keep) || !strings.HasPrefix(entry.Name(), backupPrefix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		err := removeBackupExecutables(path, names)
		if err == nil {
			err = os.Remove(path)
		}
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("remove older update backup %q: %w", path, err))
		}
	}
	return failures
}

func removeBackupExecutables(path string, names []string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("backup directory changed during cleanup")
	}
	// Keep removals tied to the validated directory if its path changes.
	backup, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer backup.Close()
	current, err := backup.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return errors.New("backup directory changed during cleanup")
	}
	files, err := fs.ReadDir(backup.FS(), ".")
	if err != nil {
		return err
	}
	for _, file := range files {
		if !file.Type().IsRegular() || !slices.Contains(names, file.Name()) {
			return fmt.Errorf("unexpected entry %q", file.Name())
		}
	}
	for _, file := range files {
		if err := backup.Remove(file.Name()); err != nil {
			return err
		}
	}
	return nil
}
