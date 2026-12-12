package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"rdt/internal/add"
)

func runComposeImageUpdates(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose image-updates", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var file string
	composeImageFileFlag(flags, &file)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose image-updates flags. " + usage)
	}
	if file == "" || flags.NArg() != 0 {
		return nil, invalidArguments("compose image-updates requires one -f <compose-file>. " + usage)
	}

	updates, err := add.CheckImageUpdates(context.Background(), file)
	if err != nil {
		return nil, err
	}
	result := composeImageUpdatesResult{Images: make([]composeImageUpdate, 0, len(updates))}
	for _, update := range updates {
		row := composeImageUpdate{ImageUpdate: update}
		if update.ProposedTag != "" {
			row.OverrideCommand = imageOverridePreview(file, update, runtime.GOOS == "windows")
		}
		result.Images = append(result.Images, row)
	}
	return result, nil
}

func composeImageFileFlag(flags *flag.FlagSet, file *string) {
	flags.Func("f", "local Compose file", func(path string) error {
		if *file != "" || path == "" || strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return errors.New("expected one printable, non-empty Compose file path")
		}
		*file = path
		return nil
	})
}

func imageOverridePreview(file string, update add.ImageUpdate, powerShell bool) string {
	override := strings.TrimSuffix(file, filepath.Ext(file)) + ".image-updates.yaml"
	image := update.Registry + "/" + update.Image + ":" + update.ProposedTag
	return fmt.Sprintf("rdt compose override %s --base %s -f %s --image %s --dry-run",
		update.Service, quoteComposePath(file, powerShell), quoteComposePath(override, powerShell), image)
}

type composeImageUpdatesResult struct {
	Images []composeImageUpdate `json:"images"`
}

type composeImageUpdate struct {
	add.ImageUpdate
	OverrideCommand string `json:"override_command,omitempty"`
}

func (result composeImageUpdatesResult) writeText(out io.Writer) error {
	if len(result.Images) == 0 {
		_, err := fmt.Fprintln(out, "No services defined in the Compose file.")
		return err
	}
	for _, image := range result.Images {
		message := fmt.Sprintf("%q", image.Service)
		if image.Image != "" {
			message += " " + image.Registry + "/" + image.Image
			if image.CurrentTag != "" {
				message += ":" + image.CurrentTag
			}
		}
		switch image.Status {
		case "update_available":
			message += " -> " + image.ProposedTag
		case "no_update_found":
			message += " (no newer comparable tag found)"
		case "lookup_failed":
			message += " (lookup failed)"
		case "skipped":
			message += " (skipped)"
		}
		if image.Reason != "" {
			message += " — " + image.Reason
		}
		if _, err := fmt.Fprintln(out, message); err != nil {
			return err
		}
		if image.OverrideCommand != "" {
			if _, err := fmt.Fprintln(out, "  "+image.OverrideCommand); err != nil {
				return err
			}
		}
	}
	return nil
}
