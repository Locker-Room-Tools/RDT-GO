package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

const catalogUsage = `Usage:
  rdt catalog validate <dir>
  rdt catalog add <name> <dir>
  rdt catalog add-remote <name> --url <https-base> --revision <commit-id> --sha256 <digest>
  rdt catalog update <name> [--revision <commit-id> --sha256 <digest>]
  rdt catalog remove <name>
  rdt catalog list`

func runCatalog(args []string) (commandResult, error) {
	if len(args) == 0 || args[len(args)-1] == "--help" || args[len(args)-1] == "-h" {
		return helpResult{catalogUsage}, nil
	}
	switch args[0] {
	case "validate":
		if len(args) != 2 || strings.HasPrefix(args[1], "-") || strings.TrimSpace(args[1]) == "" {
			return nil, invalidArguments("catalog validate requires a local directory. " + catalogUsage)
		}
		ids, err := preset.ValidateCatalog(args[1])
		if err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		return catalogValidationResult{Valid: true, Presets: ids}, nil
	case "add":
		if len(args) != 3 || strings.HasPrefix(args[1], "-") || strings.HasPrefix(args[2], "-") {
			return nil, invalidArguments("catalog add requires a name and a local directory. " + catalogUsage)
		}
		entry, err := teamcatalog.AddLocal(args[1], args[2])
		if err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		return registeredCatalogResult{entry}, nil
	case "add-remote", "update":
		return runRemoteCatalog(args[0], args[1:])
	case "remove":
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return nil, invalidArguments("catalog remove requires a name. " + catalogUsage)
		}
		if err := teamcatalog.Remove(context.Background(), args[1]); err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		return removedCatalogResult{Name: args[1]}, nil
	case "list":
		if len(args) != 1 {
			return nil, invalidArguments("catalog list takes no arguments. " + catalogUsage)
		}
		dir, err := teamcatalog.Directory()
		if err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		entries, err := teamcatalog.List()
		if err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		return catalogListResult{Directory: dir, Catalogs: entries}, nil
	default:
		return nil, invalidArguments("expected catalog validate, add, add-remote, update, remove or list. " + catalogUsage)
	}
}

type catalogValidationResult struct {
	Valid   bool     `json:"valid"`
	Presets []string `json:"presets"`
}

func (r catalogValidationResult) writeText(out io.Writer) error {
	if len(r.Presets) == 1 {
		_, err := fmt.Fprintln(out, "Catalog is valid (1 preset).")
		return err
	}
	_, err := fmt.Fprintf(out, "Catalog is valid (%d presets).\n", len(r.Presets))
	return err
}

type registeredCatalogResult struct {
	teamcatalog.Entry
}

func (r registeredCatalogResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintf(out, "Registered catalog %q at %q. Use %s/<preset> to select its presets.\n", r.Name, r.Path, r.Name)
	return err
}

type catalogListResult struct {
	Directory string              `json:"directory"`
	Catalogs  []teamcatalog.Entry `json:"catalogs"`
}

type removedCatalogResult struct {
	Name string `json:"name"`
}

func (r removedCatalogResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintf(out, "Removed catalog registration %q.\n", r.Name)
	return err
}

func (r catalogListResult) writeText(out io.Writer) error {
	if len(r.Catalogs) == 0 {
		_, err := fmt.Fprintln(out, "No catalogs registered. Use rdt catalog add <name> <dir>.")
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "CATALOG\tDIRECTORY\tPINNED REVISION")
	for _, entry := range r.Catalogs {
		revision := "-"
		if entry.Remote != nil {
			revision = entry.Remote.Revision
		}
		fmt.Fprintf(table, "%s\t%q\t%s\n", entry.Name, entry.Path, revision)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "To unregister a catalog, run rdt catalog remove <name>.")
	return err
}

func loadCatalogPreset(id, dir string) (*preset.Loaded, error) {
	key, source, err := teamcatalog.Resolve(id, dir)
	if err != nil {
		return nil, err
	}
	return preset.Load(key, source)
}

func resolveCatalogRequests(dir string, requests []add.PresetRequest) ([]add.PresetRequest, error) {
	resolved := slices.Clone(requests)
	sources := make(map[string]teamcatalog.Entry)
	for i, request := range resolved {
		namespace, _, qualified := strings.Cut(request.ID, "/")
		if !qualified {
			continue
		}
		if request.Name != "" {
			return nil, &add.Failure{Kind: add.PresetFailure, Err: errors.New("named instances require unqualified IDs from one catalog")}
		}
		// Resolve one directory per namespace for the entire transaction.
		source, ok := sources[namespace]
		if !ok {
			var err error
			_, source, err = teamcatalog.ResolveSource(request.ID, dir)
			if err != nil {
				return nil, &add.Failure{Kind: add.PresetFailure, Err: err}
			}
			sources[namespace] = source
		}
		resolved[i].CatalogDir = source.Path
		if source.Remote != nil {
			resolved[i].SourceURL = source.Remote.URL
			resolved[i].Revision = source.Remote.Revision
			resolved[i].Integrity = source.Remote.SHA256
		}
	}
	return resolved, nil
}
