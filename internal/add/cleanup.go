package add

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/format"
	"go.yaml.in/yaml/v3"
)

type CleanupPreview struct {
	Files       []string          `json:"files"`
	Environment []CleanupVariable `json:"environment"`
}

type CleanupVariable struct {
	File string `json:"file"`
	Name string `json:"name"`
}

// PreviewCleanup lists project-scoped candidates without changing any files.
func PreviewCleanup(paths []string) (CleanupPreview, error) {
	names, err := cleanupScope(paths)
	if err != nil {
		return CleanupPreview{}, &Failure{Kind: InputFailure, Err: err}
	}
	preview, err := previewCleanup(filepath.Dir(paths[0]), names, false)
	if err != nil {
		return CleanupPreview{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	return preview, nil
}

// PreviewProjectCleanup limits Compose reference checks to the configured project.
func PreviewProjectCleanup(paths ComposeFiles) (CleanupPreview, error) {
	files := []string{paths.Output}
	if paths.Base != "" {
		files = []string{paths.Base, paths.Output}
	}
	names, err := cleanupScope(files)
	if err != nil {
		return CleanupPreview{}, err
	}
	preview, err := previewCleanup(filepath.Dir(paths.Output), names, true)
	if err != nil && !errors.Is(err, errUnsafeComposeReference) {
		return CleanupPreview{}, errors.New("cannot verify cleanup candidates in the configured project directory")
	}
	return preview, err
}

func previewCleanup(dir string, names []string, scoped bool) (CleanupPreview, error) {
	dir, err := ResolveDirectory(dir)
	if err != nil {
		return CleanupPreview{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return CleanupPreview{}, err
	}
	defer root.Close()

	if err := checkCleanupLock(root); err != nil {
		return CleanupPreview{}, err
	}
	records, err := cleanupRecordFiles(root)
	if err != nil {
		return CleanupPreview{}, err
	}
	refs, compose, err := collectCleanupReferences(root, names, scoped)
	if err != nil {
		return CleanupPreview{}, err
	}
	files := make(map[string]bool)
	env := make(map[CleanupVariable]bool)
	for _, entry := range records {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var record cleanupRecord
		data, err := readCompose(root, filepath.Join(cleanupRecordsDir, entry.Name()))
		if err != nil || data.info == nil || json.Unmarshal(data.data, &record) != nil || len(record.Compose) == 0 {
			return CleanupPreview{}, errors.New("cannot read an RDT cleanup record")
		}
		if slices.ContainsFunc(record.Compose, func(name string) bool { return !slices.Contains(names, name) }) {
			continue
		}
		if len(record.Services) != 0 && !slices.ContainsFunc(record.Services, func(name string) bool { return refs.services[name] }) {
			for _, file := range record.Files {
				if file.Path == ".env" || file.Path == ".env.example" {
					continue
				}
				if snapshot, ok := refs.unusedFile(root, file.Path); ok && snapshot.info.Mode() == file.Mode &&
					snapshot.info.ModTime().UnixNano() == file.Modified && sha256.Sum256(snapshot.data) == file.Hash {
					files[file.Path] = true
				}
			}
		}
		if entry := record.Env; entry != nil {
			refs.collectEnvironment(root, *entry, env)
		}
	}

	for _, snapshot := range compose {
		if err := checkUnchanged(root, snapshot); err != nil {
			return CleanupPreview{}, err
		}
	}
	if err := checkCleanupLock(root); err != nil {
		return CleanupPreview{}, err
	}

	result := CleanupPreview{Files: slices.Sorted(maps.Keys(files)), Environment: []CleanupVariable{}}
	if result.Files == nil {
		result.Files = []string{}
	}
	for entry := range env {
		result.Environment = append(result.Environment, entry)
	}
	slices.SortFunc(result.Environment, func(a, b CleanupVariable) int {
		if a.File != b.File {
			return strings.Compare(a.File, b.File)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return result, nil
}

func checkCleanupLock(root *os.Root) error {
	if _, err := root.Lstat(lockName); !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot preview cleanup while the RDT project lock exists or is inaccessible")
	}
	return nil
}

type cleanupReferences struct {
	dir      string
	scope    *os.Root
	services map[string]bool
	paths    map[string]bool
	words    map[string]bool
}

var cleanupWord = regexp.MustCompile(`[a-zA-Z_][a-zA-Z0-9_]*`)

func collectCleanupReferences(root *os.Root, names []string, scoped bool) (cleanupReferences, []composeSnapshot, error) {
	refs := cleanupReferences{
		dir: root.Name(), services: make(map[string]bool), paths: make(map[string]bool), words: make(map[string]bool),
	}
	if scoped {
		refs.scope = root
	}
	var snapshots []composeSnapshot
	for _, name := range names {
		snapshot, err := readCompose(root, name)
		if err != nil || snapshot.info == nil {
			return refs, nil, errors.New("cleanup preview requires readable regular Compose files")
		}
		mapping, err := parseMapping(bytes.TrimPrefix(snapshot.data, bom))
		if err != nil {
			return refs, nil, errors.New("cannot read Compose mappings for cleanup")
		}
		snapshots = append(snapshots, snapshot)
		refs.addPath(name)
		services, _, err := serviceDefinitions(mapping)
		if err != nil {
			return refs, nil, err
		}
		for name := range services {
			refs.services[name] = true
		}
		if mapping != nil {
			if err := refs.walk(mapping); err != nil {
				return refs, nil, err
			}
		}
	}
	return refs, snapshots, nil
}

type cleanupVisit struct {
	node    *yaml.Node
	field   string
	section cleanupSection
}

type cleanupSection uint8

const (
	cleanupLegacy cleanupSection = iota
	cleanupRoot
	cleanupServiceNames
	cleanupService
	cleanupResourceNames
	cleanupOptions
	cleanupData
)

func (section cleanupSection) child(key *yaml.Node) cleanupSection {
	if key.Tag == "!!merge" {
		return section
	}
	switch section {
	case cleanupRoot:
		switch key.Value {
		case "services":
			return cleanupServiceNames
		case "configs", "networks", "secrets", "volumes":
			return cleanupResourceNames
		default:
			return cleanupData
		}
	case cleanupServiceNames:
		return cleanupService
	case cleanupResourceNames:
		return cleanupOptions
	case cleanupService, cleanupOptions:
		switch key.Value {
		case "annotations", "args", "depends_on", "dockerfile_inline", "environment", "extra_hosts",
			"labels", "options", "storage_opt", "sysctls", "ulimits":
			return cleanupData
		}
		if strings.HasPrefix(key.Value, "x-") {
			return cleanupData
		}
		return cleanupOptions
	default:
		return section
	}
}

// shortcut: preserve references from every supplied layer. Resolve dynamic paths
// and external Compose references before supporting previews for those projects.
func (refs cleanupReferences) walk(node *yaml.Node) error {
	section := cleanupLegacy
	if refs.scope != nil {
		section = cleanupRoot
	}
	return refs.visit(node, "", section, make(map[cleanupVisit]bool))
}

func (refs cleanupReferences) visit(node *yaml.Node, field string, section cleanupSection, visited map[cleanupVisit]bool) error {
	visit := cleanupVisit{node, field, section}
	if visited[visit] {
		return nil
	}
	visited[visit] = true
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if refs.scope != nil && key.Kind != yaml.ScalarNode {
				return errUnsafeComposeReference
			}
			if (section == cleanupRoot && key.Value == "include") || (section == cleanupService && key.Value == "extends") {
				return errUnsafeComposeReference
			}
			if section == cleanupLegacy && (key.Value == "include" || key.Value == "extends") {
				return errors.New("cleanup preview cannot verify Compose include or extends references")
			}
			childField, childSection := field, section.child(key)
			if field == "additional_contexts" && refs.scope != nil {
				// Additional context names can use the same words as Compose fields.
				childSection = section
			} else if section == cleanupLegacy || section == cleanupService || section == cleanupOptions {
				if key.Value == "build" && dereference(value).Kind == yaml.MappingNode {
					context, err := lookup(dereference(value), "context")
					if err != nil {
						return errors.New("cannot verify the Compose build context")
					}
					if context == nil || dereference(context).Value == "" {
						refs.addPath(".")
					}
				}
				switch key.Value {
				case "additional_contexts", "build", "context", "device", "devices", "dockerfile", "env_file",
					"credential_spec", "file", "label_file", "path", "source", "volumes":
					childField = key.Value
				case "format", "read_only", "required", "target", "type":
					if refs.scope != nil {
						childField = ""
					}
				}
			}
			if childSection == cleanupData {
				childField = ""
			}
			refs.addWords(key.Value)
			if err := refs.visit(value, childField, childSection, visited); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if err := refs.visit(child, field, section, visited); err != nil {
				return err
			}
		}
	case yaml.AliasNode:
		return refs.visit(node.Alias, field, section, visited)
	case yaml.ScalarNode:
		value := node.Value
		refs.addWords(value)
		if field != "" && (strings.Contains(value, "$") || strings.HasPrefix(value, "~")) {
			if refs.scope != nil {
				return errUnsafeComposeReference
			}
			return errors.New("cleanup preview cannot verify dynamic Compose paths")
		}
		if field == "volumes" {
			if volume, err := format.ParseVolume(value); err == nil && volume.Type == "bind" {
				value = volume.Source
			} else if err == nil && (refs.scope != nil || volume.Source != "" && volume.Target != "") {
				// Named volumes have no project file path here.
				return nil
			}
		}
		if field == "credential_spec" {
			value = strings.TrimPrefix(value, "file://")
		}
		if field == "additional_contexts" {
			if _, path, ok := strings.Cut(value, "="); ok {
				value = path
			}
		}
		if refs.scope != nil && field != "" && !projectReference(refs.scope, value) {
			return errUnsafeComposeReference
		}
		refs.addPath(value)
	}
	return nil
}

func (refs cleanupReferences) addWords(value string) {
	if refs.words == nil {
		return
	}
	for _, word := range cleanupWord.FindAllString(value, -1) {
		refs.words[word] = true
	}
}

func (refs cleanupReferences) addPath(path string) {
	if path == "" || refs.paths == nil {
		return
	}
	if refs.scope != nil && filepath.IsLocal(path) && !strings.ContainsAny(path, `:\`) && !projectReference(refs.scope, path) {
		// An unclassified reference may resolve to an owned file.
		refs.paths[strings.ToLower(refs.dir)] = true
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(refs.dir, path)
	}
	refs.paths[strings.ToLower(filepath.Clean(path))] = true
	if refs.scope != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		refs.paths[strings.ToLower(resolved)] = true
	}
}

func (refs cleanupReferences) unusedFile(root *os.Root, path string) (composeSnapshot, bool) {
	name, err := filepath.Localize(path)
	if err != nil || name == "." || (refs.scope != nil && !projectReference(root, name)) {
		return composeSnapshot{}, false
	}
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() || strings.EqualFold(parent, cleanupRecordsDir) {
			return composeSnapshot{}, false
		}
	}
	absolute := strings.ToLower(filepath.Join(refs.dir, name))
	for source := range refs.paths {
		if rel, err := filepath.Rel(source, absolute); err == nil && filepath.IsLocal(rel) {
			return composeSnapshot{}, false
		}
	}
	snapshot, err := readCompose(root, name)
	if err != nil || snapshot.info == nil {
		return composeSnapshot{}, false
	}
	return snapshot, true
}

func (refs cleanupReferences) collectEnvironment(root *os.Root, owned ownedEnvironment, result map[CleanupVariable]bool) {
	if owned.Path != ".env" && owned.Path != ".env.example" {
		return
	}
	snapshot, ok := refs.unusedFile(root, owned.Path)
	data := snapshot.data
	if !ok || owned.Size <= 0 || owned.Size > len(data) || sha256.Sum256(data[:owned.Size]) != owned.Hash {
		return
	}
	words := make(map[string]int)
	for _, word := range cleanupWord.FindAll(data, -1) {
		words[string(word)]++
	}
	for _, name := range owned.Names {
		// The recorded assignment accounts for one occurrence. A second
		// occurrence might be a duplicate declaration or another use.
		if !refs.words[name] && words[name] == 1 {
			result[CleanupVariable{File: owned.Path, Name: name}] = true
		}
	}
}
