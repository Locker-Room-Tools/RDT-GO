package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"rdt/internal/diagnostics"
)

func runComposeStatus(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose status", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	flags.Func("f", "Compose file in merge order", func(path string) error {
		if path == "" {
			return errors.New("expected a non-empty Compose file path")
		}
		files = append(files, path)
		return nil
	})
	projectName := flags.String("project-name", "", "Compose project name")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose status flags. " + usage)
	}
	if len(files) == 0 || flags.NArg() != 0 {
		return nil, invalidArguments("compose status requires explicit -f paths. " + usage)
	}
	report, err := diagnostics.ReadComposeStatus(context.Background(), files, *projectName)
	return composeStatusResult{report}, err
}

type composeStatusResult struct {
	diagnostics.ComposeStatus
}

func (result composeStatusResult) writeText(out io.Writer) error {
	if len(result.Services) == 0 {
		_, err := fmt.Fprintln(out, "No services in the selected Compose model.")
		return err
	}
	var text strings.Builder
	for _, service := range result.Services {
		fmt.Fprintf(&text, "%s  %s\n", service.Name, service.State)
		for _, container := range service.Containers {
			fmt.Fprintf(&text, "  %s  %s  %s\n", container.Name, container.State, container.Health)
			for _, port := range container.Ports {
				published := strconv.Itoa(int(port.Published))
				if port.HostIP != "" {
					published = net.JoinHostPort(port.HostIP, published)
				}
				fmt.Fprintf(&text, "    %s -> %d/%s\n", published, port.Target, port.Protocol)
			}
		}
	}
	_, err := io.WriteString(out, text.String())
	return err
}
