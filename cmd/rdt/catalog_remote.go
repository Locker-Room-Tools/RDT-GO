package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
	"rdt/internal/teamcatalog"
)

func runRemoteCatalog(action string, args []string) (commandResult, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, invalidArguments("catalog " + action + " requires a name. " + catalogUsage)
	}
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var pin teamcatalog.Pin
	flags.StringVar(&pin.Revision, "revision", "", "full Git commit ID")
	flags.StringVar(&pin.SHA256, "sha256", "", "SHA-256 of the ZIP")
	register := action == "add-remote"
	if register {
		flags.StringVar(&pin.URL, "url", "", "trusted HTTPS archive base URL")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return nil, invalidArguments("invalid options for catalog " + action + ". " + catalogUsage)
	}
	if register && pin.URL == "" {
		return nil, invalidArguments("catalog add-remote requires --url. " + catalogUsage)
	}
	if (register || flags.NFlag() != 0) && (pin.Revision == "" || pin.SHA256 == "") {
		return nil, invalidArguments("set --revision and --sha256 together. " + catalogUsage)
	}

	var entry teamcatalog.Entry
	var err error
	if register {
		entry, err = teamcatalog.AddRemote(context.Background(), args[0], pin)
	} else {
		entry, err = teamcatalog.Update(context.Background(), args[0], pin.Revision, pin.SHA256)
	}
	if err != nil {
		return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
	}
	return remoteCatalogResult{Entry: entry, registered: register}, nil
}

type remoteCatalogResult struct {
	teamcatalog.Entry
	registered bool
}

func (r remoteCatalogResult) writeText(out io.Writer) error {
	action := "Updated"
	if r.registered {
		action = "Registered"
	}
	_, err := fmt.Fprintf(out, "%s remote catalog %q at revision %s (SHA-256 %s).\n",
		action, r.Name, r.Remote.Revision, r.Remote.SHA256)
	return err
}
