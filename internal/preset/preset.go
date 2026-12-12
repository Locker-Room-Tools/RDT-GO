package preset

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"go.yaml.in/yaml/v3"
)

//go:embed builtin
var builtin embed.FS

var presetID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var templateKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var hostnameLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

type Result struct {
	Compose    []byte
	Files      []File
	HasSecrets bool
}

type File struct {
	Path string
	Data []byte
}

type manifest struct {
	named         InstanceInfo
	Instance      *instanceDeclaration    `yaml:"instance"`
	FormatVersion yaml.Node               `yaml:"format_version"`
	ID            string                  `yaml:"id"`
	Category      string                  `yaml:"category"`
	Compose       string                  `yaml:"compose"`
	Parameters    map[string]parameter    `yaml:"parameters"`
	Files         map[string]fileTemplate `yaml:"files"`
}

type parameter struct {
	Type     string    `yaml:"type"`
	Default  yaml.Node `yaml:"default"`
	Min      yaml.Node `yaml:"min"`
	Max      yaml.Node `yaml:"max"`
	Required bool      `yaml:"required"`
	Secret   bool      `yaml:"secret"`
}

type fileTemplate struct {
	Source string `yaml:"source"`
	Path   string `yaml:"path"`
	When   string `yaml:"when"`
}

type templateData struct {
	Params    map[string]any
	Files     map[string]string
	Instance  string
	envPrefix string
}

// TextValue is an override supplied in text form, such as a CLI key=value flag.
type TextValue string

// Loaded holds the manifest and rooted template source for one preset.
type Loaded struct {
	source   fs.FS
	config   manifest
	close    func()
	builtin  bool
	instance string
}

// Load opens one preset and reads its manifest.
func Load(id, dir string) (*Loaded, error) {
	source, closePreset, err := openPreset(id, dir)
	if err != nil {
		return nil, err
	}

	config, err := readManifest(source, id)
	if err != nil {
		defer closePreset()
		if dir == "" {
			if _, statErr := fs.Stat(source, "."); errors.Is(statErr, fs.ErrNotExist) {
				return nil, &UnknownPreset{ID: id}
			}
		}
		return nil, fmt.Errorf("preset %q: %w", id, err)
	}
	return &Loaded{source: source, config: config, close: closePreset, builtin: dir == ""}, nil
}

// SupportsInstances reports explicit opt-in on this manifest.
func (p *Loaded) SupportsInstances() bool { return p.config.Instance != nil }

// IsBuiltin reports whether the preset came from the built-in catalog.
func (p *Loaded) IsBuiltin() bool { return p.builtin }

// ID returns the loaded preset's catalog key.
func (p *Loaded) ID() string { return p.config.ID }

func (p *Loaded) Close() {
	p.close()
}

// Render loads a preset from dir/ID or, when dir is empty, the embedded catalog.
func Render(id, dir string, overrides map[string]any) (Result, error) {
	p, err := Load(id, dir)
	if err != nil {
		return Result{}, err
	}
	defer p.Close()

	return p.Render(overrides)
}

// Render uses the same manifest that Describe presents to callers.
func (p *Loaded) Render(overrides map[string]any) (Result, error) {
	result, err := render(p.source, p.config, overrides, p.instance)
	if err == nil && p.instance != "" && !p.builtin {
		for _, file := range result.Files {
			if !strings.HasPrefix(filepath.ToSlash(file.Path), p.instance+"/") {
				return Result{}, errors.New("local named output files must be inside the instance directory")
			}
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("preset %q: %w", p.config.ID, err)
	}
	return result, nil
}

func readManifest(source fs.FS, id string) (manifest, error) {
	data, err := readRegular(source, "preset.yaml")
	if err != nil {
		return manifest{}, errors.New("cannot read preset.yaml")
	}

	var config manifest
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil || decoder.Decode(new(yaml.Node)) != io.EOF {
		return manifest{}, errors.New("preset.yaml must contain one valid manifest")
	}

	var version int
	if config.FormatVersion.Kind != yaml.ScalarNode || config.FormatVersion.ShortTag() != "!!int" ||
		config.FormatVersion.Decode(&version) != nil || version != 1 || config.ID != id {
		return manifest{}, errors.New("preset.yaml requires format_version 1 and a matching ID")
	}

	if config.Instance != nil {
		var err error
		config.named, err = instanceInfo(config)
		if err != nil {
			return manifest{}, err
		}
	}
	return config, nil
}

// UnknownParameter carries only names from a text override, never its value.
type UnknownParameter struct {
	Name    string
	Choices []string
}

func (e *UnknownParameter) Error() string {
	return fmt.Sprintf("unknown parameter %q", e.Name)
}

func render(source fs.FS, config manifest, overrides map[string]any, instance string) (Result, error) {
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		if _, ok := config.Parameters[key]; !ok {
			if _, text := overrides[key].(TextValue); text {
				return Result{}, &UnknownParameter{Name: key, Choices: slices.Sorted(maps.Keys(config.Parameters))}
			}
			return Result{}, errors.New("unknown parameter in supplied object")
		}
	}

	result := Result{}
	values := templateData{Params: make(map[string]any), Files: make(map[string]string), Instance: instance}
	if instance != "" {
		values.envPrefix = "RDT_" + strings.ToUpper(strings.ReplaceAll(instance, "-", "_")) + "_"
	}
	pathValues := templateData{Params: make(map[string]any), Instance: instance}
	for _, key := range slices.Sorted(maps.Keys(config.Parameters)) {
		if !templateKey.MatchString(key) {
			return Result{}, errors.New("invalid parameter name in preset.yaml")
		}

		param := config.Parameters[key]
		raw, supplied := overrides[key]
		value, err := param.value(raw, supplied)
		if err != nil {
			return Result{}, fmt.Errorf("parameter %q %w", key, err)
		}

		values.Params[key] = value
		if param.Secret {
			result.HasSecrets = result.HasSecrets || supplied || param.Default.Kind != 0
		} else {
			pathValues.Params[key] = value
		}
	}

	fileKeys := slices.Sorted(maps.Keys(config.Files))
	paths := make(map[string]bool, len(fileKeys))
	for _, key := range fileKeys {
		if !templateKey.MatchString(key) {
			return Result{}, errors.New("invalid file name in preset.yaml")
		}

		file := config.Files[key]
		if file.When != "" {
			condition, err := execute(file.When, pathValues)
			if err != nil {
				return Result{}, fmt.Errorf("cannot render preset.yaml files.%s.when: %w", key, err)
			}
			switch strings.TrimSpace(string(condition)) {
			case "false":
				continue
			case "true":
			default:
				return Result{}, fmt.Errorf("preset.yaml files.%s.when must render true or false", key)
			}
		}

		output, err := execute(file.Path, pathValues)
		if err != nil {
			return Result{}, fmt.Errorf("cannot render output path in preset.yaml files.%s.path: %w", key, err)
		}

		name, ok := outputPath(string(output))
		if !ok {
			return Result{}, fmt.Errorf("invalid output path for file %q", key)
		}
		if paths[name] {
			return Result{}, errors.New("duplicate file output path")
		}

		paths[name] = true
		values.Files[key] = "./" + name
	}

	for name := range paths {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if paths[dir] {
				return Result{}, errors.New("a file output path contains another file output path")
			}
		}
	}

	for _, key := range fileKeys {
		mountPath, enabled := values.Files[key]
		if !enabled {
			continue
		}
		content, err := renderFile(source, config.Files[key].Source, values)
		if err != nil {
			return Result{}, fmt.Errorf("file %q: %w", key, err)
		}
		result.Files = append(result.Files, File{Path: strings.TrimPrefix(mountPath, "./"), Data: content})
	}

	compose, err := renderFile(source, config.Compose, values)
	if err != nil {
		return Result{}, fmt.Errorf("render Compose template: %w", err)
	}
	result.Compose = compose
	return result, nil
}

// ValidateAnswer checks a supplied value without rendering the preset.
func (p *Loaded) ValidateAnswer(name string, value TextValue) error {
	param, ok := p.config.Parameters[name]
	if !ok {
		return fmt.Errorf("unknown parameter %q", name)
	}
	if _, err := param.value(value, true); err != nil {
		return fmt.Errorf("parameter %q %w", name, err)
	}
	return nil
}

func (p parameter) value(raw any, supplied bool) (any, error) {
	var tag string
	var value any
	switch p.Type {
	case "string":
		tag, value = "!!str", ""
	case "integer":
		return p.integerValue(raw, supplied)
	case "boolean":
		tag, value = "!!bool", false
	default:
		return nil, errors.New("has an invalid type")
	}

	if p.Min.Kind != 0 || p.Max.Kind != 0 {
		return nil, errors.New("min and max are only supported on integer parameters")
	}

	if p.Default.Kind != 0 {
		if p.Default.Kind != yaml.ScalarNode || p.Default.ShortTag() != tag || p.Default.Decode(&value) != nil {
			return nil, fmt.Errorf("default must be a YAML %s", p.Type)
		}
	} else if !supplied && p.Required {
		return nil, errors.New("is required")
	}
	if !supplied {
		return value, nil
	}

	switch raw := raw.(type) {
	case TextValue:
		if p.Type == "string" {
			return string(raw), nil
		}
		if raw == "true" || raw == "false" {
			return raw == "true", nil
		}
	case string:
		if p.Type == "string" {
			return raw, nil
		}
	case bool:
		if p.Type == "boolean" {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("must be a %s", p.Type)
}

func (p parameter) integerValue(raw any, supplied bool) (int64, error) {
	min, max, err := p.integerBounds()
	if err != nil {
		return 0, err
	}

	var value int64
	if p.Default.Kind != 0 {
		if !decodeInteger(p.Default, &value) {
			return 0, errors.New("default must be a YAML integer within the signed 64-bit range")
		}
		if err := p.checkIntegerBounds(value, min, max); err != nil {
			return 0, fmt.Errorf("default %w", err)
		}
	} else if !supplied && p.Required {
		return 0, errors.New("is required")
	}

	if supplied {
		switch raw := raw.(type) {
		case int64:
			value = raw
		case TextValue:
			value, err = strconv.ParseInt(string(raw), 10, 64)
			if err != nil {
				return 0, errors.New("must be an integer")
			}
		default:
			return 0, errors.New("must be an integer")
		}
	}

	return value, p.checkIntegerBounds(value, min, max)
}

func (p parameter) integerBounds() (int64, int64, error) {
	var min, max int64
	if p.Min.Kind != 0 && !decodeInteger(p.Min, &min) {
		return 0, 0, errors.New("min must be a YAML integer within the signed 64-bit range")
	}
	if p.Max.Kind != 0 && !decodeInteger(p.Max, &max) {
		return 0, 0, errors.New("max must be a YAML integer within the signed 64-bit range")
	}
	if p.Min.Kind != 0 && p.Max.Kind != 0 && min > max {
		return 0, 0, errors.New("min must be less than or equal to max")
	}

	return min, max, nil
}

func decodeInteger(node yaml.Node, value *int64) bool {
	return node.Kind == yaml.ScalarNode && node.ShortTag() == "!!int" && node.Decode(value) == nil
}

func (p parameter) checkIntegerBounds(value, min, max int64) error {
	hasMin, hasMax := p.Min.Kind != 0, p.Max.Kind != 0
	if (!hasMin || value >= min) && (!hasMax || value <= max) {
		return nil
	}

	switch {
	case p.Secret:
		return errors.New("is outside the allowed integer range")
	case hasMin && hasMax:
		return fmt.Errorf("must be between %d and %d (inclusive)", min, max)
	case hasMin:
		return fmt.Errorf("must be at least %d", min)
	default:
		return fmt.Errorf("must be at most %d", max)
	}
}

func outputPath(name string) (string, bool) {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, `\:$`) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}

	for part := range strings.SplitSeq(name, "/") {
		if part == ".." {
			return "", false
		}
	}
	name = path.Clean(name)
	return name, name != "." && fs.ValidPath(name) && filepath.IsLocal(name)
}

func readRegular(source fs.FS, name string) ([]byte, error) {
	if cleaned, ok := outputPath(name); !ok || cleaned != name {
		return nil, errors.New("invalid template source path")
	}
	info, err := fs.Stat(source, name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("template source must be a readable regular file")
	}

	data, err := fs.ReadFile(source, name)
	if err != nil {
		return nil, errors.New("cannot read template source")
	}
	return data, nil
}

func renderFile(source fs.FS, name string, values templateData) ([]byte, error) {
	data, err := readRegular(source, name)
	if err != nil {
		return nil, fmt.Errorf("template %q: %w", name, err)
	}

	rendered, err := execute(string(data), values)
	if err != nil {
		return nil, fmt.Errorf("template %q: %w", name, err)
	}
	return rendered, nil
}

func validHostname(name string) bool {
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if !hostnameLabel.MatchString(label) {
			return false
		}
	}
	return true
}

const templateName = "preset"

func execute(source string, values templateData) ([]byte, error) {
	tmpl, err := parseTemplate(source, values)
	if err != nil {
		return nil, err
	}

	var output bytes.Buffer
	if err := tmpl.Execute(&output, values); err != nil {
		return nil, safeTemplateError("cannot execute template", err)
	}
	return output.Bytes(), nil
}

func parseTemplate(source string, values templateData) (*template.Template, error) {
	functions := template.FuncMap{
		"instanceService": func(defaultName string) string {
			if values.Instance == "" {
				return defaultName
			}
			return strconv.Quote(values.Instance)
		},
		"defaultEnv": func(name, fallback string) string {
			return "${" + values.envPrefix + name + ":-" + fallback + "}"
		},
		"requiredEnv": func(name string) string {
			name = values.envPrefix + name
			return "${" + name + ":?set " + name + "}"
		},
		"quote": func(value any) (string, error) {
			quoted, err := json.Marshal(fmt.Sprint(value))
			return string(quoted), err
		},
		"dir": func(name string) string {
			return "./" + path.Dir(name)
		},
		"hostname": func(name string) (string, error) {
			host, ok := values.Params[name].(string)
			if !ok {
				return "", errors.New("hostname needs a string parameter")
			}
			if !validHostname(host) {
				return "", rejectedParameter{name: name, reason: "must be an ASCII hostname"}
			}
			return host, nil
		},
		"rejectParam": func(name string) (string, error) {
			if _, ok := values.Params[name]; !ok {
				return "", errors.New("unknown parameter")
			}
			return "", rejectedParameter{name: name, reason: "conflicts with the selected preset settings"}
		},
	}

	tmpl, err := template.New(templateName).Option("missingkey=error").Funcs(functions).Parse(source)
	if err != nil {
		return nil, safeTemplateError("invalid template syntax", err)
	}

	return tmpl, nil
}

type rejectedParameter struct {
	name   string
	reason string
}

func (e rejectedParameter) Error() string {
	return fmt.Sprintf("parameter %q %s", e.name, e.reason)
}

func safeTemplateError(message string, err error) error {
	var rejected rejectedParameter
	if errors.As(err, &rejected) {
		message = rejected.Error()
	}

	// shortcut: the standard library exposes template positions in error text, so keep only the numeric line and fall back when the prefix changes.
	if location, ok := strings.CutPrefix(err.Error(), "template: "+templateName+":"); ok {
		if field, _, ok := strings.Cut(location, ":"); ok {
			if line, err := strconv.Atoi(field); err == nil && line > 0 {
				return fmt.Errorf("%s at line %d", message, line)
			}
		}
	}
	return errors.New(message)
}
