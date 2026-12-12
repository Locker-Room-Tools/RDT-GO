package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

func runPresetDiscovery(args []string) (commandResult, error) {
	command, args := args[0], args[1:]

	var id string
	if command == "show" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id, args = args[0], args[1:]
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("preset-dir", "", "local preset catalog")
	var details bool
	if command == "list" {
		flags.BoolVar(&details, "details", false, "show preset metadata")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid " + command + " flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}

	if command == "list" {
		ids, err := teamcatalog.PresetIDs(*dir)
		if err != nil {
			return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
		}
		result := presetListResult{Presets: ids}
		if details {
			result.Details = make(presetDetailsResult, 0, len(ids))
			for _, id := range ids {
				key, source, _ := teamcatalog.Resolve(id, *dir)
				metadata := preset.DescribeMetadata(key, source)
				metadata.ID = id
				result.Details = append(result.Details, metadata)
			}
		}
		return result, nil
	}
	if id == "" {
		return nil, invalidArguments("preset show requires a preset ID. " + usage)
	}

	loaded, err := loadCatalogPreset(id, *dir)
	if err != nil {
		return nil, &add.Failure{Kind: add.PresetFailure, Err: err}
	}
	defer loaded.Close()
	parameters, err := loaded.Describe()
	if err != nil {
		return nil, &add.Failure{Kind: add.PresetFailure, Err: err}
	}
	result := presetDescriptionResult{Preset: id, Parameters: parameters}
	if loaded.SupportsInstances() && !strings.Contains(id, "/") {
		result.instances, err = preset.Instances(*dir)
		if err != nil {
			return nil, &add.Failure{Kind: add.PresetFailure, Err: err}
		}
	}
	return result, nil
}

type presetListResult struct {
	Presets []string            `json:"presets"`
	Details presetDetailsResult `json:"details,omitzero"`
}

func (r presetListResult) writeText(out io.Writer) error {
	if r.Details != nil {
		return r.Details.writeText(out)
	}
	if len(r.Presets) == 0 {
		return nil
	}
	_, err := fmt.Fprintln(out, strings.Join(r.Presets, "\n"))
	return err
}

type presetDetailsResult []preset.Metadata

func (rows presetDetailsResult) writeText(out io.Writer) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PRESET\tCATEGORY\tDEFAULT IMAGE\tDEFAULT PUBLISHED PORTS\tHEALTHCHECK")
	for _, row := range rows {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", row.ID, catalogCell(row.Category), catalogCell(row.Image), catalogCell(row.Ports), row.Healthcheck)
	}
	return table.Flush()
}

func catalogCell(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
}

type presetDescriptionResult struct {
	instances  *preset.InstanceCatalog
	Preset     string                 `json:"preset"`
	Parameters []preset.ParameterInfo `json:"parameters"`
}

func (r presetDescriptionResult) writeText(out io.Writer) error {
	var text bytes.Buffer
	fmt.Fprintf(&text, "Preset %q\n", r.Preset)
	if len(r.Parameters) == 0 {
		text.WriteString("No parameters.\n")
	} else {
		table := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "PARAMETER\tTYPE\tREQUIRED\tSECRET\tDEFAULT\tMIN\tMAX")
		for _, p := range r.Parameters {
			fmt.Fprintf(table, "%s\t%s\t%t\t%t\t%s\t%s\t%s\n",
				p.Name, p.Type, p.Required, p.Secret, parameterDefault(p), formatBound(p.Min), formatBound(p.Max))
		}
		// The tabwriter writes to an in-memory buffer.
		_ = table.Flush()
	}

	if err := writeNamedUsage(&text, r.instances, r.Preset); err != nil {
		return err
	}
	_, err := out.Write(text.Bytes())
	return err
}

func writeNamedUsage(text *bytes.Buffer, catalog *preset.InstanceCatalog, id string) error {
	if catalog == nil {
		return nil
	}
	info := catalog.Lookup(id)
	if info.Storage == "" {
		return nil
	}
	text.WriteString("\nNamed instances (bundle v2)\n")
	ref := info.Reference
	if ref.Parameter == "" {
		text.WriteString("  No outgoing references\n")
		return nil
	}
	required := "Optional"
	if ref.Required {
		required = "Required"
	}
	fmt.Fprintf(text, "  %s reference   references.%s\n", required, ref.Parameter)
	text.WriteString("  PROVIDER             INTERNAL ADDRESS\n")
	for _, id := range ref.Providers {
		provider := catalog.Lookup(id)
		port, err := provider.ServicePort(nil)
		if err != nil {
			return err
		}
		label := strconv.FormatInt(port, 10)
		if provider.ServicePortParameter != "" {
			label = "<" + provider.ServicePortParameter + ">"
		}
		address := ref.Address("<instance>", label)
		if ref.PortParameter != "" {
			address += ", " + ref.PortParameter + "=" + label
		}
		fmt.Fprintf(text, "  %-20s %s\n", id, address)
	}
	return nil
}

func parameterDefault(p preset.ParameterInfo) string {
	if !p.HasDefault {
		return "-"
	}
	if p.Secret {
		return "<redacted>"
	}
	if raw, ok := p.Default.(string); ok {
		return strconv.Quote(raw)
	}
	return fmt.Sprint(p.Default)
}

func formatBound(value *int64) string {
	if value == nil {
		return "-"
	}
	return strconv.FormatInt(*value, 10)
}
