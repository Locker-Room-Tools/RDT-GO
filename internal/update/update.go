// Package update updates installations made from the official RDT portable archives.
package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

type Result struct {
	InstalledVersion     string `json:"installed_version"`
	LatestVersion        string `json:"latest_version"`
	Status               string `json:"status"`
	Asset                string `json:"asset"`
	Backup               string `json:"backup_directory,omitempty"`
	BackupCleanupWarning string `json:"backup_cleanup_warning,omitempty"`
}

type Decision string

const (
	Install Decision = "install"
	Defer   Decision = "deferred"
	Skip    Decision = "skipped"
)

// Run checks for a release and applies it only when approve returns Install.
// A nil approve checks for updates without changing the installation.
func Run(ctx context.Context, installed string, approve func(Result) (Decision, error)) (Result, error) {
	var executable string
	if approve != nil {
		var err error
		executable, err = os.Executable()
		if err != nil {
			return Result{}, fmt.Errorf("locate the running RDT executable: %w", err)
		}
	}
	return run(ctx, newClient(), executable, runtime.GOOS, runtime.GOARCH, installed, approve)
}

func run(ctx context.Context, client *http.Client, executable, goos, goarch, installed string, approve func(Result) (Decision, error)) (Result, error) {
	extension, candidates := platforms(goos, goarch)
	if len(candidates) == 0 {
		return Result{}, fmt.Errorf("RDT has no portable archive for %s/%s", goos, goarch)
	}
	current, stable := parseVersion(installed)
	if approve != nil && !stable {
		return Result{}, fmt.Errorf("cannot update build %q; install a stable RDT release first", installed)
	}

	var runningInfo os.FileInfo
	if approve != nil {
		var err error
		runningInfo, err = executableInfo(executable)
		if err != nil {
			return Result{}, err
		}
	}
	release, newest, err := latestRelease(ctx, client)
	if err != nil {
		return Result{}, err
	}
	var archive asset
	for _, platform := range candidates {
		name := "rdt-" + release.Tag + "-" + platform + extension
		archive, err = release.asset(name, maxArchive)
		if err != nil {
			return Result{}, err
		}
		if archive.Name != "" {
			break
		}
	}
	if archive.Name == "" {
		return Result{}, fmt.Errorf("RDT %s has no portable archive for %s/%s", release.Tag, goos, goarch)
	}
	manifest, err := release.asset("SHA256SUMS", maxMetadata)
	if err != nil {
		return Result{}, err
	}
	if manifest.Name == "" {
		return Result{}, fmt.Errorf("RDT %s has no SHA256SUMS release asset", release.Tag)
	}

	result := Result{InstalledVersion: installed, LatestVersion: release.Tag, Asset: archive.Name}
	switch {
	case !stable:
		result.Status = "unknown_installed_version"
	case slices.Compare(current[:], newest[:]) > 0:
		result.Status = "installed_version_is_newer"
	case current == newest:
		result.Status = "up_to_date"
	case approve == nil:
		result.Status = "update_available"
	default:
		dir, err := portableDirectory(executable, goos, goarch)
		if err != nil {
			return Result{}, err
		}
		decision, err := approve(result)
		if err != nil {
			return Result{}, err
		}
		switch decision {
		case Defer, Skip:
			result.Status = string(decision)
			return result, nil
		case Install:
		default:
			return Result{}, errors.New("invalid update decision")
		}
		backup, cleanupErr, err := install(ctx, client, dir, goos, goarch, runningInfo, manifest, archive)
		if err != nil {
			return Result{}, err
		}
		result.Status = "updated"
		result.Backup = backup
		if cleanupErr != nil {
			result.BackupCleanupWarning = cleanupErr.Error()
		}
	}
	return result, nil
}

func install(ctx context.Context, client *http.Client, dir, goos, goarch string, executableInfo os.FileInfo, manifest, archive asset) (backup string, backupCleanupErr, err error) {
	stage := filepath.Join(dir, ".rdt-install")
	if err := os.Mkdir(stage, 0700); err != nil {
		return "", nil, fmt.Errorf("acquire installation lock %q: %w", stage, err)
	}
	defer func() {
		if backup != "" && err != nil {
			return // Keep the lock and staged files until an incomplete rollback is repaired.
		}
		if cleanupErr := os.RemoveAll(stage); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove installation lock %q (backup %q): %w", stage, backup, cleanupErr))
		}
	}()
	programs, err := installedPrograms(dir, goos, goarch)
	if err != nil {
		return "", nil, err
	}
	if !os.SameFile(executableInfo, programs[len(programs)-1].info) {
		return "", nil, errors.New("RDT changed during the update check; retry from the current installation")
	}

	var sums bytes.Buffer
	if _, err := manifest.download(ctx, client, &sums); err != nil {
		return "", nil, err
	}
	expected, err := checksum(sums.String(), archive.Name)
	if err != nil {
		return "", nil, err
	}

	path := filepath.Join(stage, archive.Name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", nil, err
	}
	digest, downloadErr := archive.download(ctx, client, file)
	if err = errors.Join(downloadErr, file.Close()); err != nil {
		return "", nil, err
	}
	if digest != expected {
		return "", nil, fmt.Errorf("SHA-256 mismatch for %s", archive.Name)
	}
	var names []string
	for _, program := range programs {
		names = append(names, program.name)
	}
	if err := extract(path, archive.Name, names); err != nil {
		return "", nil, fmt.Errorf("stage RDT executables: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	backup, err = replace(dir, stage, programs, os.Rename)
	if err != nil {
		return backup, nil, err
	}
	return backup, pruneBackups(dir, backup, goos), nil
}
