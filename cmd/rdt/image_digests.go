package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
)

func runComposeImageDigests(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose image-digests", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var file string
	composeImageFileFlag(flags, &file)
	service := flags.String("service", "", "one service to inspect or apply")
	resolve := flags.Bool("resolve", false, "resolve tags through Docker Hub")
	digest := flags.String("apply", "", "apply a reviewed sha256 digest offline")
	image := flags.String("expect-image", "", "the Compose image as reviewed")
	platform := flags.String("expect-platform", "", "the Compose platform as reviewed, if declared")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose image-digests flags. " + usage)
	}
	if file == "" || flags.NArg() != 0 {
		return nil, invalidArguments("compose image-digests requires one -f <compose-file>. " + usage)
	}
	var applying, expecting bool
	flags.Visit(func(f *flag.Flag) {
		applying = applying || f.Name == "apply"
		expecting = expecting || f.Name == "expect-image" || f.Name == "expect-platform"
	})
	if applying {
		if *resolve || *service == "" || *image == "" || *digest == "" {
			return nil, invalidArguments("--apply requires a digest, --service, and --expect-image, and cannot be combined with --resolve")
		}
		result, err := add.ApplyImageDigest(file, *service, *image, *platform, *digest)
		if err != nil && result.Status != add.Applied {
			return nil, err
		}
		return imageDigestChangeResult{result, *service}, err
	}
	if expecting {
		return nil, invalidArguments("--expect-image and --expect-platform require --apply")
	}
	rows, err := add.InspectImageDigests(context.Background(), file, *service, *resolve)
	if err != nil {
		return nil, err
	}
	return composeImageDigestsResult{Images: rows}, nil
}

type composeImageDigestsResult struct {
	Images []add.ImageDigest `json:"images"`
}

func (r composeImageDigestsResult) writeText(out io.Writer) error {
	var text strings.Builder
	for _, row := range r.Images {
		fmt.Fprintf(&text, "%q  %s", row.Service, row.Status)
		for _, field := range []struct{ label, value string }{
			{"registry", row.Registry}, {"current", row.CurrentImage}, {"platform", row.Platform},
			{"proposed", row.ProposedImage}, {"digest", row.ResolvedDigest}, {"kind", row.DigestKind},
			{"resolved platform", row.ResolvedPlatform},
		} {
			if field.value != "" {
				fmt.Fprintf(&text, "  %s=%q", field.label, field.value)
			}
		}
		if row.Reason != "" {
			fmt.Fprintf(&text, "  %s", row.Reason)
		}
		text.WriteByte('\n')
	}
	_, err := io.WriteString(out, text.String())
	return err
}

type imageDigestChangeResult struct {
	add.ChangeResult
	Service string `json:"service"`
}

func (r imageDigestChangeResult) writeText(out io.Writer) error {
	if r.Status == add.Applied {
		_, err := fmt.Fprintf(out, "Applied the reviewed image digest for %q.\n", r.Service)
		return err
	}
	_, err := fmt.Fprintf(out, "Service %q already uses the reviewed image digest.\n", r.Service)
	return err
}
