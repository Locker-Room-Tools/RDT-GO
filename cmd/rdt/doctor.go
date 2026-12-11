package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
)

const doctorUsage = "Usage: rdt [--json] doctor [-f <compose-file>]"

func runDoctor(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := flags.String("f", defaultComposePath, "Compose file in the project directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{doctorUsage}, nil
		}
		return nil, invalidArguments(doctorUsage)
	}
	if flags.NArg() != 0 || *target == "" {
		return nil, invalidArguments(doctorUsage)
	}
	report := doctorResult{add.Doctor(*target)}
	if report.Status == "needs_attention" {
		return report, &add.Failure{Kind: add.ProjectFailure, Err: errors.New("project needs attention")}
	}
	return report, nil
}

type doctorResult struct {
	add.DoctorResult
}

func (r doctorResult) writeText(out io.Writer) error {
	var report strings.Builder
	fmt.Fprintf(&report, "Project diagnostics %s\n", strings.ReplaceAll(r.Status, "_", " "))
	for _, check := range r.Checks {
		fmt.Fprintf(&report, "%s  %s", strings.ReplaceAll(check.Check, "_", " "), strings.ReplaceAll(check.Status, "_", " "))
		if check.Path != "" {
			fmt.Fprintf(&report, "  %q", check.Path)
		}
		if check.Permissions != "" {
			fmt.Fprintf(&report, "  (mode %s)", check.Permissions)
		}
		if check.Guidance != "" {
			fmt.Fprintf(&report, "\n  %s", check.Guidance)
		}
		report.WriteByte('\n')
	}
	for _, operation := range r.Operations {
		fmt.Fprintf(&report, "History entry %d  %s\n  %s\n", operation.ID, operation.Status, operation.Guidance)
	}
	_, err := io.WriteString(out, report.String())
	return err
}
