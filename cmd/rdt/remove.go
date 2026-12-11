package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
)

func runRemove(args []string) (commandResult, error) {
	if len(args) == 0 {
		return nil, invalidArguments("remove requires a service name. " + usage)
	}
	if args[0] == "--help" || args[0] == "-h" {
		return helpResult{usage}, nil
	}
	if args[0] == "" || strings.HasPrefix(args[0], "-") {
		return nil, invalidArguments("remove requires a service name. " + usage)
	}

	flags := flag.NewFlagSet("remove", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	paths := add.ComposeFiles{Output: defaultComposePath}
	flags.StringVar(&paths.Output, "f", paths.Output, "path to the selected Compose file")
	flags.StringVar(&paths.Base, "base", "", "base Compose file when editing an override")
	dryRun := flags.Bool("dry-run", false, "show the proposed diff")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid remove flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}
	if err := validateComposeFlags(flags, &paths); err != nil {
		return nil, err
	}

	result, err := add.Remove(paths, args[0], *dryRun)
	if err != nil && result.Status != add.Applied {
		return nil, err
	}
	return removeResult{result}, err
}

type removeResult struct {
	add.RemoveResult
}

func (r removeResult) writeText(out io.Writer) error {
	var text bytes.Buffer
	action := "Removed"
	if r.Status == add.Planned {
		action = "Would remove"
	}
	fmt.Fprintf(&text, "%s the %q entry from %q.\n", action, r.Service, r.Files[0].Path)

	if r.ServicePresent {
		fmt.Fprintf(&text, "Service %q is present in the model formed by the supplied Compose files.\n", r.Service)
	} else {
		fmt.Fprintf(&text, "Service %q is absent from the model formed by the supplied Compose files.\n", r.Service)
	}
	if len(r.Dependents) != 0 {
		fmt.Fprintf(&text, "Warning: these services still declare depends_on for %q: %s.\n",
			r.Service, strings.Join(r.Dependents, ", "))
	}
	if r.Status == add.Applied && !r.ServicePresent {
		text.WriteString("For manual cleanup review, run rdt compose cleanup-preview with one -f per project Compose file, in merge order.\n")
	}
	text.WriteString(r.Diff)
	_, err := out.Write(text.Bytes())
	return err
}
