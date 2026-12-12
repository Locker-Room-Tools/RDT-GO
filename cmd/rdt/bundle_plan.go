package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
)

func runBundlePlan(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("bundle plan", flag.ContinueOnError)
	check := flags.Bool("check", false, "fail if the plan contains any changes")
	input, err := managedBundleInput(flags, args)
	if errors.Is(err, flag.ErrHelp) {
		return helpResult{bundleUsage}, nil
	}
	if err != nil {
		return nil, err
	}
	plan, err := add.PlanBundle(input)
	if err != nil {
		return nil, err
	}
	result := bundlePlanResult{BundlePlan: plan}
	for _, resource := range plan.Resources {
		switch resource.Status {
		case add.BundleCreate, add.BundleUpdate, add.BundleUnchanged:
		default:
			return result, &add.Failure{Kind: add.ProjectFailure, Err: errors.New("bundle requires manual review")}
		}
	}
	if *check && plan.HasDrift() {
		return result, &add.Failure{Kind: add.ProjectFailure, Err: errors.New("bundle changes detected")}
	}
	return result, nil
}

func managedBundleInput(flags *flag.FlagSet, args []string) (add.ManagedBundleInput, error) {
	var input add.ManagedBundleInput
	flags.SetOutput(io.Discard)
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		input.Path, args = args[0], args[1:]
	}
	profile := bundleProfileFlag(flags)
	flags.StringVar(&input.PresetDir, "preset-dir", "", "local preset catalog")
	flags.StringVar(&input.Paths.Output, "f", defaultComposePath, "Compose file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return input, err
		}
		return input, invalidArguments("invalid " + flags.Name() + " flags. " + bundleUsage)
	}
	if input.Path == "" || flags.NArg() != 0 {
		return input, invalidArguments(flags.Name() + " requires one file. " + bundleUsage)
	}
	if err := validateComposeFlags(flags, &input.Paths); err != nil {
		return input, err
	}
	input.Profile = *profile
	input.Load = func(path string) ([]add.PresetRequest, error) {
		requests, err := readBundle(path, input.Profile)
		if err != nil {
			return nil, err
		}
		return resolveCatalogRequests(input.PresetDir, requests)
	}
	return input, nil
}

type bundlePlanResult struct {
	add.BundlePlan
}

func (r bundlePlanResult) writeText(out io.Writer) error {
	for _, resource := range r.Resources {
		line := fmt.Sprintf("%-12s %s %q", resource.Status, resource.Kind, resource.Target)
		if resource.Reason != "" {
			line += "  " + resource.Reason
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}
