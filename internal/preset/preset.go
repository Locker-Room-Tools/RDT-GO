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
	"os"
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
	FormatVersion yaml.Node               `yaml:"format_version"`
	ID            string                  `yaml:"id"`
	Compose       string                  `yaml:"compose"`
	Parameters    map[string]parameter    `yaml:"parameters"`
	Files         map[string]fileTemplate `yaml:"files"`
}

type parameter struct {
	Type     string    `yaml:"type"`
	Default  yaml.Node `yaml:"default"`
	Required bool      `yaml:"required"`
	Secret   bool      `yaml:"secret"`
}

type fileTemplate struct {
	Source string `yaml:"source"`
	Path   string `yaml:"path"`
}

type templateData struct {
	Params map[string]any
	Files  map[string]string
}

// Render loads a preset from dir/ID or, when dir is empty, the embedded catalog.
func Render(id, dir string, overrides map[string]string) (Result, error) {
	if !presetID.MatchString(id) {
		return Result{}, errors.New("invalid preset ID")
	}
	var source fs.FS
	if dir == "" {
		embedded, err := fs.Sub(builtin, "builtin/"+id)
		if err != nil {
			return Result{}, fmt.Errorf("preset %q: not found in embedded catalog", id)
		}
		source = embedded
	} else {
		catalog, err := os.OpenRoot(dir)
		if err != nil {
			return Result{}, errors.New("cannot open preset catalog")
		}
		defer catalog.Close()
		local, err := catalog.OpenRoot(id)
		if err != nil {
			return Result{}, fmt.Errorf("preset %q: cannot open preset directory", id)
		}
		defer local.Close()
		source = local.FS()
	}
	result, err := render(source, id, overrides)
	if err != nil {
		return Result{}, fmt.Errorf("preset %q: %w", id, err)
	}
	return result, nil
}

func render(source fs.FS, id string, overrides map[string]string) (Result, error) {
	data, err := readRegular(source, "preset.yaml")
	if err != nil {
		return Result{}, errors.New("cannot read preset.yaml")
	}
	var config manifest
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil || decoder.Decode(new(yaml.Node)) != io.EOF {
		return Result{}, errors.New("preset.yaml must contain one valid manifest")
	}
	var version int
	if config.FormatVersion.Kind != yaml.ScalarNode || config.FormatVersion.ShortTag() != "!!int" ||
		config.FormatVersion.Decode(&version) != nil || version != 1 || config.ID != id {
		return Result{}, errors.New("preset.yaml requires format_version 1 and a matching ID")
	}
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		if _, ok := config.Parameters[key]; !ok {
			return Result{}, fmt.Errorf("unknown parameter %q", key)
		}
	}

	result := Result{}
	values := templateData{Params: make(map[string]any), Files: make(map[string]string)}
	pathValues := templateData{Params: make(map[string]any)}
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
		output, err := execute(config.Files[key].Path, pathValues)
		if err != nil {
			return Result{}, fmt.Errorf("cannot render output path for file %q", key)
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
		result.Files = append(result.Files, File{Path: name})
	}
	for _, file := range result.Files {
		for dir := path.Dir(file.Path); dir != "."; dir = path.Dir(dir) {
			if paths[dir] {
				return Result{}, errors.New("a file output path contains another file output path")
			}
		}
	}
	for i, key := range fileKeys {
		content, err := renderFile(source, config.Files[key].Source, values)
		if err != nil {
			return Result{}, fmt.Errorf("file %q: %w", key, err)
		}
		result.Files[i].Data = content
	}
	result.Compose, err = renderFile(source, config.Compose, values)
	if err != nil {
		return Result{}, fmt.Errorf("render Compose template: %w", err)
	}
	return result, nil
}

func (p parameter) value(raw string, supplied bool) (any, error) {
	var tag string
	var value any
	switch p.Type {
	case "string":
		tag, value = "!!str", ""
	case "integer":
		tag, value = "!!int", int64(0)
	case "boolean":
		tag, value = "!!bool", false
	default:
		return nil, errors.New("has an invalid type")
	}
	if p.Default.Kind != 0 {
		if p.Default.Kind != yaml.ScalarNode || p.Default.ShortTag() != tag || p.Default.Decode(&value) != nil {
			return nil, fmt.Errorf("default must be a YAML %s", p.Type)
		}
		if integer, ok := value.(int); ok {
			value = int64(integer)
		}
		if _, ok := value.(uint64); ok {
			return nil, errors.New("default integer is out of range")
		}
	} else if !supplied && p.Required {
		return nil, errors.New("is required")
	}
	if !supplied {
		return value, nil
	}
	switch p.Type {
	case "string":
		return raw, nil
	case "integer":
		if integer, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return integer, nil
		}
	case "boolean":
		if raw == "true" || raw == "false" {
			return raw == "true", nil
		}
	}
	return nil, fmt.Errorf("must be a %s", p.Type)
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
		return nil, err
	}
	return execute(string(data), values)
}

func execute(source string, values templateData) ([]byte, error) {
	functions := template.FuncMap{"quote": func(value any) (string, error) {
		quoted, err := json.Marshal(fmt.Sprint(value))
		return string(quoted), err
	}}
	tmpl, err := template.New("preset").Option("missingkey=error").Funcs(functions).Parse(source)
	if err != nil {
		return nil, errors.New("invalid template syntax")
	}
	var output bytes.Buffer
	if tmpl.Execute(&output, values) != nil {
		// Template execution errors can contain parameter values.
		return nil, errors.New("cannot execute template")
	}
	return output.Bytes(), nil
}
