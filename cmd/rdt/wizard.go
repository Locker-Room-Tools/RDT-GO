package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func runWizard(args []string, input io.Reader, out io.Writer) (err error) {
	if len(args) == 0 {
		return invalidArguments("wizard requires a preset ID. " + usage)
	}
	if args[0] == "--help" || args[0] == "-h" {
		return commandHelp([]string{"wizard"}, helpResult{usage}).writeText(out)
	}
	if args[0] == "" || strings.HasPrefix(args[0], "-") {
		return invalidArguments("wizard requires a preset ID. " + usage)
	}

	flags := flag.NewFlagSet("wizard", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("preset-dir", "", "local preset catalog")
	paths := add.ComposeFiles{Output: defaultComposePath}
	flags.StringVar(&paths.Output, "f", paths.Output, "path to the Compose output file")
	flags.StringVar(&paths.Base, "base", "", "existing Compose file to check before writing an override")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return commandHelp([]string{"wizard"}, helpResult{usage}).writeText(out)
		}
		return invalidArguments("invalid wizard flags. " + usage)
	}
	if flags.NArg() != 0 {
		return invalidArguments("unexpected positional arguments. " + usage)
	}
	if err := validateComposeFlags(flags, &paths); err != nil {
		return err
	}

	loaded, err := loadCatalogPreset(args[0], *dir)
	if err != nil {
		return err
	}
	defer loaded.Close()

	if file, ok := input.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		fd := int(file.Fd())
		state, rawErr := term.MakeRaw(fd)
		if rawErr != nil {
			return errors.New("cannot configure terminal input for the wizard")
		}
		defer func() {
			err = errors.Join(err, term.Restore(fd, state))
		}()

		return configureTerminalPreset(paths, loaded, input, out)
	}

	scanner := bufio.NewScanner(input)
	return configurePreset(paths, loaded, out, func(prompt string, _ bool) (string, error) {
		if _, err := io.WriteString(out, prompt); err != nil {
			return "", err
		}
		if scanner.Scan() {
			return scanner.Text(), nil
		}
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	})
}

func configureTerminalPreset(paths add.ComposeFiles, loaded *preset.Loaded, input io.Reader, out io.Writer) error {
	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{input, out}, "")
	// Terminal.Write can redraw a partial password after an interrupted read.
	return configurePreset(paths, loaded, rawTerminalOutput{out}, func(prompt string, secret bool) (string, error) {
		var line string
		var err error
		if secret {
			line, err = terminal.ReadPassword(prompt)
		} else {
			terminal.SetPrompt(prompt)
			line, err = terminal.ReadLine()
		}
		if err != nil {
			fmt.Fprint(out, "\r\n")
		}
		return line, err
	})
}

// rawTerminalOutput supplies line endings while terminal output processing is off.
type rawTerminalOutput struct{ io.Writer }

func (w rawTerminalOutput) Write(data []byte) (int, error) {
	_, err := io.WriteString(w.Writer, strings.ReplaceAll(string(data), "\n", "\r\n"))
	if err != nil {
		return 0, err
	}
	return len(data), nil
}

const prometheusURLRequired = "Prometheus discovery is incomplete. Enter an explicit URL."

func configurePreset(paths add.ComposeFiles, loaded *preset.Loaded, out io.Writer, read func(string, bool) (string, error)) error {
	parameters, err := loaded.Describe()
	if err != nil {
		return err
	}

	var options add.Options
	chooseNetwork := func() error {
		var networks []string
		if loaded.IsBuiltin() {
			networks, err = add.DeclaredNetworks(paths)
			if err != nil {
				return err
			}
		}

		if len(networks) != 0 {
			if _, err := fmt.Fprintf(out, "Declared Compose networks %q\n", networks); err != nil {
				return err
			}
			answer, err := read("Network (name or quoted entry, blank for preset default) ", false)
			if errors.Is(err, io.EOF) {
				return io.EOF
			}
			if err != nil {
				return errors.New("cannot read the Compose network")
			}
			options.Network = answer
			for _, name := range networks {
				if strconv.Quote(name) == answer {
					options.Network = name
					break
				}
			}
		}

		return nil
	}
	mapPrometheus := loaded.IsBuiltin() && loaded.ID() == "grafana"
	discover := loaded.IsBuiltin() && add.HasSuggestions(loaded.ID())
	if discover {
		if err := chooseNetwork(); err != nil {
			if errors.Is(err, io.EOF) {
				return wizardCanceled(out)
			}
			return err
		}
	}
	overrides := make(map[string]any, len(parameters))
	for _, p := range parameters {
		var urls []string
		var requireURL bool
		prompt := parameterPrompt(p)
		var suggestions []string
		if discover && !mapPrometheus && !otherOutputSelected(loaded.ID(), p.Name, overrides) {
			choices, discoveryErr := add.Suggestions(paths, loaded.ID(), p.Name, options.Network)
			if discoveryErr != nil {
				if _, err := fmt.Fprintf(out, "%s discovery warning (%v). Enter a manual value or keep the preset default.\n", p.Name, discoveryErr); err != nil {
					return err
				}
			}
			suggestions = choices
			for i, value := range choices {
				if _, err := fmt.Fprintf(out, "  @%d. %s\n", i+1, value); err != nil {
					return err
				}
			}
			if len(choices) > 0 {
				prompt = "Choose @number or type a value. " + prompt
			}
		}
		if mapPrometheus && p.Name == "prometheus_url" {
			var discoveryErr error
			urls, discoveryErr = add.Suggestions(paths, loaded.ID(), p.Name, options.Network)
			requireURL = errors.Is(discoveryErr, add.ErrIncompleteDiscovery)
			switch {
			case requireURL:
				prompt = "prometheus_url (" + prometheusURLRequired + ") "
			case len(urls) == 1:
				p.Default = urls[0]
				prompt = parameterPrompt(p)
			case len(urls) > 1:
				for i, url := range urls {
					if _, err := fmt.Fprintf(out, "  %d. %s\n", i+1, url); err != nil {
						return err
					}
				}
				prompt = "prometheus_url (choose a service number or enter a custom URL) "
			}
		}
		for {
			line, err := read(prompt, p.Secret)
			if errors.Is(err, io.EOF) {
				return wizardCanceled(out)
			}
			if err != nil {
				return errors.New("cannot read the wizard answer")
			}
			if p.Type != "string" {
				line = strings.TrimSpace(line)
			}
			if len(suggestions) > 0 && strings.HasPrefix(line, "@") {
				index, err := strconv.Atoi(line[1:])
				if err != nil || index < 1 || index > len(suggestions) {
					if _, err := fmt.Fprintln(out, "Choose a listed @number or enter a manual value."); err != nil {
						return err
					}
					continue
				}
				line = suggestions[index-1]
			}
			if requireURL && strings.TrimSpace(line) == "" {
				continue
			}
			if len(urls) == 1 && line == "" {
				line = urls[0]
			}
			if len(urls) > 1 {
				choice, err := strconv.Atoi(strings.TrimSpace(line))
				switch {
				case err == nil && choice >= 1 && choice <= len(urls):
					line = urls[choice-1]
				case strings.TrimSpace(line) == "" || err == nil:
					if _, err := fmt.Fprintln(out, "Choose a listed service number or enter a custom URL."); err != nil {
						return err
					}
					continue
				}
			}
			if line == "" && !p.Required {
				break
			}

			value, err := wizardValue(loaded, p, line)
			if err != nil {
				if _, writeErr := fmt.Fprintln(out, err); writeErr != nil {
					return writeErr
				}
				continue
			}
			overrides[p.Name] = value
			break
		}
	}

	if !discover {
		if err := chooseNetwork(); err != nil {
			if errors.Is(err, io.EOF) {
				return wizardCanceled(out)
			}
			return err
		}
	}
	if add.SupportsDataMount(loaded) {
		mount, err := readWizardDataMount(read)
		if errors.Is(err, io.EOF) {
			return wizardCanceled(out)
		}
		if err != nil {
			return err
		}
		options.Mount = mount
	}

	for {
		advanced := false
		result, err := add.RunConfirmed(paths, loaded, overrides, options, func(plan add.ChangeResult) (bool, error) {
			if err := (changeResult{ChangeResult: plan}).writeText(out); err != nil {
				return false, err
			}
			answer, err := read("Apply this plan? [y/N/a for advanced settings and dependencies] ", false)
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			if err != nil {
				return false, errors.New("cannot read the wizard confirmation")
			}
			answer = strings.ToLower(strings.TrimSpace(answer))
			advanced = answer == "a"
			return answer == "y" || answer == "yes", nil
		})
		var conflict *add.PortConflict
		if errors.As(err, &conflict) {
			port, err := wizardPort(conflict, out, read)
			if errors.Is(err, io.EOF) {
				return wizardCanceled(out)
			}
			if err != nil {
				return err
			}
			options.PortChoice = &port
			continue
		}
		if err != nil {
			return err
		}
		if advanced {
			if err := wizardAdvanced(paths, loaded, overrides, &options, read); err != nil {
				if errors.Is(err, io.EOF) {
					return wizardCanceled(out)
				}
				return err
			}
			continue
		}
		if result.Status != add.Applied {
			return wizardCanceled(out)
		}

		if _, err := fmt.Fprintln(out, "Applied the Compose plan."); err != nil {
			return err
		}
		if err := (changeResult{ChangeResult: result}).writeText(out); err != nil {
			return err
		}
		if loaded.IsBuiltin() {
			if admin := add.SuggestedAdmin(paths, loaded.ID(), options.Network); admin != "" {
				_, err := fmt.Fprintf(out, "Optional admin UI: use rdt wizard %s with the same Compose files and network. Select %s for db_host.\n", admin, loaded.ID())
				return err
			}
		}
		return nil
	}
}

func readWizardDataMount(read func(string, bool) (string, error)) (add.DataMount, error) {
	answer, err := read("Data mount (blank for preset default, 1 for named volume, 2 for bind mount) ", false)
	if errors.Is(err, io.EOF) {
		return add.DataMount{}, err
	}
	if err != nil {
		return add.DataMount{}, errors.New("cannot read the data mount choice")
	}
	var mount add.DataMount
	var prompt string
	switch strings.TrimSpace(answer) {
	case "":
		return mount, nil
	case "1":
		mount.Kind, prompt = add.VolumeMount, "Compose volume key (existing or new) "
	case "2":
		mount.Kind, prompt = add.BindMount, "Host path "
	default:
		return mount, invalidArguments("choose a preset default, named volume or bind mount")
	}
	mount.Source, err = read(prompt, false)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errors.New("cannot read the data mount source")
	}
	return mount, err
}

func wizardCanceled(out io.Writer) error {
	_, err := fmt.Fprintln(out, "Canceled. No files written.")
	return err
}

func parameterPrompt(p preset.ParameterInfo) string {
	details := []string{p.Type}
	if p.Type == "boolean" {
		details[0] = "true/false"
	}
	if p.Secret {
		details = append(details, "hidden")
	}
	switch {
	case p.Required:
		details = append(details, "required")
	case p.HasDefault:
		details = append(details, "default "+parameterDefault(p))
	default:
		details = append(details, "optional")
	}
	if p.Min != nil {
		details = append(details, "min "+formatBound(p.Min))
	}
	if p.Max != nil {
		details = append(details, "max "+formatBound(p.Max))
	}
	return fmt.Sprintf("%s (%s) ", p.Name, strings.Join(details, ", "))
}

func wizardValue(loaded *preset.Loaded, p preset.ParameterInfo, line string) (preset.TextValue, error) {
	if line == "" {
		return "", fmt.Errorf("parameter %q is required", p.Name)
	}
	if p.Type == "string" && strings.HasPrefix(line, "\"") {
		var value string
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			return "", fmt.Errorf("parameter %q has an invalid quoted string", p.Name)
		}
		line = value
	}
	value := preset.TextValue(line)
	return value, loaded.ValidateAnswer(p.Name, value)
}

func otherOutputSelected(id, key string, answers map[string]any) bool {
	var other string
	switch {
	case id == "logstash" && key == "opensearch_url":
		other = "elasticsearch_url"
	case id == "logstash" && key == "elasticsearch_url":
		other = "opensearch_url"
	case id == "filebeat" && key == "elasticsearch_url":
		other = "logstash_address"
	case id == "filebeat" && key == "logstash_address":
		other = "elasticsearch_url"
	default:
		return false
	}
	return answers[other] != nil && fmt.Sprint(answers[other]) != ""
}
