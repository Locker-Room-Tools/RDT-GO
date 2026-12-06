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

	"rdt/internal/preset"
)

func runPresetDiscovery(args []string, out io.Writer) error {
	command, args := args[0], args[1:]

	var id string
	if command == "show" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id, args = args[0], args[1:]
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("preset-dir", "", "local preset catalog")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(out, usage)
			return err
		}
		return errors.New("invalid " + command + " flags. " + usage)
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments. " + usage)
	}

	if command == "list" {
		ids, err := preset.List(*dir)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		_, err = fmt.Fprintln(out, strings.Join(ids, "\n"))
		return err
	}
	if id == "" {
		return errors.New("preset show requires a preset ID. " + usage)
	}

	parameters, err := preset.Describe(id, *dir)
	if err != nil {
		return err
	}
	return printPreset(out, id, parameters)
}

func printPreset(out io.Writer, id string, parameters []preset.ParameterInfo) error {
	var text bytes.Buffer
	fmt.Fprintf(&text, "Preset %q\n", id)
	if len(parameters) == 0 {
		text.WriteString("No parameters.\n")
	} else {
		table := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "PARAMETER\tTYPE\tREQUIRED\tSECRET\tDEFAULT\tMIN\tMAX")
		for _, p := range parameters {
			value := "-"
			if p.HasDefault {
				if p.Secret {
					value = "<redacted>"
				} else if raw, ok := p.Default.(string); ok {
					value = strconv.Quote(raw)
				} else {
					value = fmt.Sprint(p.Default)
				}
			}

			fmt.Fprintf(table, "%s\t%s\t%t\t%t\t%s\t%s\t%s\n",
				p.Name, p.Type, p.Required, p.Secret, value, formatBound(p.Min), formatBound(p.Max))
		}
		// The tabwriter writes to an in-memory buffer.
		_ = table.Flush()
	}

	_, err := out.Write(text.Bytes())
	return err
}

func formatBound(value *int64) string {
	if value == nil {
		return "-"
	}
	return strconv.FormatInt(*value, 10)
}
