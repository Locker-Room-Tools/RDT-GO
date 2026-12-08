package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"rdt/internal/update"
	"rdt/internal/version"
)

const updateUsage = "Usage: rdt update [--check | --yes]"

func runUpdate(args []string, input io.Reader, out io.Writer, jsonMode bool) (commandResult, error) {
	var option string
	if len(args) == 1 {
		switch args[0] {
		case "--help", "-h":
			return helpResult{updateUsage}, nil
		case "--check", "--yes":
			option = args[0]
		default:
			return nil, invalidArguments(updateUsage)
		}
	} else if len(args) != 0 {
		return nil, invalidArguments(updateUsage)
	}
	if jsonMode && option == "" {
		return nil, invalidArguments("JSON updates require --check or --yes")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var approve func(update.Result) (update.Decision, error)
	switch option {
	case "--yes":
		approve = func(update.Result) (update.Decision, error) { return update.Install, nil }
	case "":
		approve = func(result update.Result) (update.Decision, error) {
			return confirmUpdate(ctx, input, out, result)
		}
	}
	result, err := update.Run(ctx, version.Value, approve)
	if err != nil {
		return nil, err
	}
	if result.Status == "update_available" {
		skipped, err := isUpdateSkipped(result.LatestVersion)
		if err != nil {
			return nil, err
		}
		if skipped {
			result.Status = string(update.Skip)
		}
	}
	return updateResult{result}, nil
}

func confirmUpdate(ctx context.Context, input io.Reader, out io.Writer, result update.Result) (update.Decision, error) {
	skipped, err := isUpdateSkipped(result.LatestVersion)
	if err != nil {
		return update.Defer, err
	}
	if skipped {
		return update.Skip, nil
	}
	if _, err := fmt.Fprintf(out, "RDT %s is available (installed %s).\nInstall now? [y/N/s] (s skips this release)\n", result.LatestVersion, result.InstalledVersion); err != nil {
		return update.Defer, err
	}
	if input == nil {
		return update.Defer, nil
	}

	type answer struct {
		text string
		err  error
	}
	// A terminal read can block after the command context is cancelled.
	read := make(chan answer, 1)
	go func() {
		scanner := bufio.NewScanner(input)
		scanner.Scan()
		read <- answer{scanner.Text(), scanner.Err()}
	}()
	select {
	case <-ctx.Done():
		return update.Defer, ctx.Err()
	case reply := <-read:
		if reply.err != nil {
			return update.Defer, reply.err
		}
		switch strings.ToLower(strings.TrimSpace(reply.text)) {
		case "y", "yes":
			return update.Install, nil
		case "", "n", "no":
			return update.Defer, nil
		case "s", "skip":
			return update.Skip, saveSkippedUpdate(result.LatestVersion)
		default:
			return update.Defer, invalidArguments("enter y, n, or s to choose an update action")
		}
	}
}

func skippedUpdatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rdt", "skipped-update"), nil
}

func isUpdateSkipped(release string) (bool, error) {
	path, err := skippedUpdatePath()
	if err != nil {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read skipped update: %w", err)
	}
	return strings.TrimSpace(string(data)) == release, nil
}

func saveSkippedUpdate(release string) error {
	path, err := skippedUpdatePath()
	if err != nil {
		return fmt.Errorf("locate update preferences: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create update preferences directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".skipped-update-*")
	if err != nil {
		return fmt.Errorf("stage skipped update: %w", err)
	}
	defer os.Remove(file.Name())
	_, writeErr := fmt.Fprintln(file, release)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write skipped update: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("save skipped update: %w", err)
	}
	return nil
}

type updateResult struct {
	update.Result
}

func (r updateResult) writeText(out io.Writer) error {
	var message string
	switch r.Status {
	case "unknown_installed_version":
		message = fmt.Sprintf("Cannot compare build %s with the latest stable release %s.", r.InstalledVersion, r.LatestVersion)
	case "installed_version_is_newer":
		message = fmt.Sprintf("Installed RDT %s is newer than the latest stable release %s.", r.InstalledVersion, r.LatestVersion)
	case "up_to_date":
		message = fmt.Sprintf("RDT %s is up to date.", r.InstalledVersion)
	case "update_available":
		message = fmt.Sprintf("RDT %s is available (installed %s). Run rdt update to update a portable installation.", r.LatestVersion, r.InstalledVersion)
	case string(update.Defer):
		message = fmt.Sprintf("Update to RDT %s deferred.", r.LatestVersion)
	case string(update.Skip):
		message = fmt.Sprintf("RDT %s is marked as skipped. Run rdt update --yes to install it anyway.", r.LatestVersion)
	case "updated":
		message = fmt.Sprintf("Updated RDT from %s to %s. Previous executables are in %s.", r.InstalledVersion, r.LatestVersion, r.Backup)
	}
	if r.BackupCleanupWarning != "" {
		message += "\nWarning: " + r.BackupCleanupWarning
	}
	_, err := fmt.Fprintf(out, "%s\nRelease archive: %s\n", message, r.Asset)
	return err
}
