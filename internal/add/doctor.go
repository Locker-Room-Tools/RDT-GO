package add

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"rdt/internal/history"
)

type DoctorResult struct {
	Status     string            `json:"status"`
	Checks     []DoctorCheck     `json:"checks"`
	Operations []DoctorOperation `json:"operations"`
}

type DoctorCheck struct {
	Check       string `json:"check"`
	Status      string `json:"status"`
	Path        string `json:"path,omitempty"`
	Permissions string `json:"permissions,omitempty"`
	Guidance    string `json:"guidance,omitempty"`
}

type DoctorOperation struct {
	ID       int64          `json:"id"`
	Status   history.Status `json:"status"`
	Guidance string         `json:"guidance"`
}

func Doctor(path string) DoctorResult {
	r := DoctorResult{Status: "healthy", Operations: []DoctorOperation{}}
	dir := filepath.Dir(path)
	project := DoctorCheck{Check: "project", Status: "ready", Path: dir}
	root, err := os.OpenRoot(dir)
	if err != nil {
		project.Status, project.Guidance = "unavailable", "Select an accessible project directory with -f."
		if errors.Is(err, os.ErrNotExist) {
			project.Status = "missing"
		}
		r.addCheck(project, true)
		return r
	}
	defer root.Close()
	if info, err := root.Stat("."); err != nil {
		project.Status, project.Guidance = "unavailable", "Check project directory permissions."
	} else {
		project.Permissions = modePermissions(info)
		mode := info.Mode().Perm()
		if runtime.GOOS != "windows" && (mode&0o444 == 0 || mode&0o222 == 0 || mode&0o111 == 0) {
			project.Status, project.Guidance = "restricted", "Check that your account can read, write, and search the project directory."
		}
	}
	r.addCheck(project, project.Status != "ready")

	target := checkDoctorTarget(root, path)
	r.addCheck(target, target.Status != "ready")
	lock := DoctorCheck{Check: "project_lock", Status: "absent", Path: filepath.Join(dir, lockName)}
	if _, err := root.Lstat(lockName); err == nil {
		lock.Status = "present"
		lock.Guidance = "A write may be active or interrupted. Check for a running RDT writer before following the lock recovery guide."
		if info, err := root.Lstat(undoCompanionDir); err == nil && info.IsDir() {
			lock.Guidance += fmt.Sprintf(" Preserve staged companions at %q for inspection.", filepath.Join(dir, undoCompanionDir))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		lock.Status, lock.Guidance = "unavailable", "Check permissions on the project directory and lock path."
	}
	r.addCheck(lock, lock.Status != "absent")

	journal := history.Inspect(root)
	r.addCheck(DoctorCheck{Check: "history", Status: journal.Status, Path: journal.Directory, Guidance: journal.Guidance},
		journal.Status != history.InspectionReady && journal.Status != history.InspectionMissing)
	for _, entry := range journal.Entries {
		var guidance string
		switch entry.Status {
		case history.Pending:
			guidance = "Check that the writer has exited, then run rdt history to check for recovery."
		case history.Interrupted:
			guidance = "Inspect the project files and any remaining lock directory before following the recovery guide."
		default:
			continue
		}
		r.Operations = append(r.Operations, DoctorOperation{ID: entry.ID, Status: entry.Status, Guidance: guidance})
		r.Status = "needs_attention"
	}
	return r
}

func (r *DoctorResult) addCheck(check DoctorCheck, needsAttention bool) {
	r.Checks = append(r.Checks, check)
	if needsAttention {
		r.Status = "needs_attention"
	}
}

func checkDoctorTarget(root *os.Root, path string) DoctorCheck {
	check := DoctorCheck{Check: "compose", Status: "ready", Path: path}
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		check.Status, check.Guidance = "missing", "Select an existing Compose file with -f, or add a service to initialize a new project."
	case err != nil:
		check.Status, check.Guidance = "unavailable", "Check permissions on the Compose file and its directory."
	case !info.Mode().IsRegular():
		check.Status, check.Guidance = "non_regular", "Select a regular Compose file with -f."
	default:
		check.Permissions = modePermissions(info)
		if runtime.GOOS == "windows" || info.Mode().Perm()&0o444 != 0 {
			if file, err := root.Open(name); err == nil {
				_ = file.Close()
				return check
			}
		}
		check.Status, check.Guidance = "unavailable", "Check read permissions for the Compose file."
	}
	return check
}

func modePermissions(info os.FileInfo) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	return fmt.Sprintf("%04o", info.Mode().Perm())
}
