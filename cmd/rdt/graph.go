package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"rdt/internal/add"
)

func runComposeGraph(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose graph", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	flags.Func("f", "Compose file in merge order", func(path string) error {
		files = append(files, path)
		return nil
	})
	format := flags.String("format", "text", "output format (text or mermaid)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose graph flags. " + usage)
	}
	if len(files) < 1 || len(files) > 2 || flags.NArg() != 0 {
		return nil, invalidArguments("compose graph requires one or two -f paths. " + usage)
	}
	if *format != "text" && *format != "mermaid" {
		return nil, invalidArguments("compose graph format must be text or mermaid")
	}
	paths := add.ComposeFiles{Output: files[len(files)-1]}
	if len(files) == 2 {
		paths.Base = files[0]
	}
	if err := validateComposePaths(paths, len(files) == 2, true); err != nil {
		return nil, invalidArguments(err.Error())
	}
	services, err := add.InspectCompose(paths)
	if err != nil {
		return nil, &add.Failure{Kind: add.ProjectFailure, Err: err}
	}
	return newComposeGraph(services, *format == "mermaid"), nil
}

type composeGraphResult struct {
	Nodes   []composeGraphNode `json:"nodes"`
	Edges   []composeGraphEdge `json:"edges"`
	mermaid bool
}

type composeGraphNode struct {
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
}

type composeGraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func newComposeGraph(services []add.ComposeService, mermaid bool) composeGraphResult {
	graph := composeGraphResult{
		Nodes:   make([]composeGraphNode, 0, len(services)),
		Edges:   []composeGraphEdge{},
		mermaid: mermaid,
	}
	defined := make(map[string]bool, len(services))
	// InspectCompose returns both services and their dependencies in sorted order.
	for _, service := range services {
		defined[service.Name] = true
		for _, dependency := range service.DependsOn {
			if _, present := defined[dependency]; !present {
				defined[dependency] = false
			}
			graph.Edges = append(graph.Edges, composeGraphEdge{From: service.Name, To: dependency})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(defined)) {
		graph.Nodes = append(graph.Nodes, composeGraphNode{Name: name, Missing: !defined[name]})
	}
	return graph
}

func (node composeGraphNode) label() string {
	if node.Missing {
		return node.Name + " (missing)"
	}
	return node.Name
}

func (graph composeGraphResult) writeText(out io.Writer) error {
	var text strings.Builder
	switch {
	case graph.mermaid:
		graph.writeMermaid(&text)
	case len(graph.Nodes) == 0:
		text.WriteString("No services.\n")
	default:
		text.WriteString("Services\n")
		for _, node := range graph.Nodes {
			fmt.Fprintf(&text, "  %s\n", node.label())
		}
		if len(graph.Edges) > 0 {
			text.WriteString("Dependencies\n")
			for _, edge := range graph.Edges {
				fmt.Fprintf(&text, "  %s -> %s\n", edge.From, edge.To)
			}
		}
	}
	_, err := io.WriteString(out, text.String())
	return err
}

func (graph composeGraphResult) writeMermaid(text *strings.Builder) {
	text.WriteString("flowchart TD\n")
	ids := make(map[string]int, len(graph.Nodes))
	for id, node := range graph.Nodes {
		ids[node.Name] = id
		// Inspection restricts names to ASCII letters, numbers, dots, underscores and hyphens.
		fmt.Fprintf(text, "  n%d[%q]\n", id, node.label())
	}
	for _, edge := range graph.Edges {
		fmt.Fprintf(text, "  n%d --> n%d\n", ids[edge.From], ids[edge.To])
	}
}
