package add

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

const cleanupRecordsDir = ".rdt-cleanup"

type cleanupRecord struct {
	Compose  []string          `json:"compose"`
	Services []string          `json:"services,omitempty"`
	Files    []ownedFile       `json:"files,omitempty"`
	Env      *ownedEnvironment `json:"environment,omitempty"`
}

type ownedFile struct {
	Path     string            `json:"path"`
	Hash     [sha256.Size]byte `json:"hash"`
	Mode     os.FileMode       `json:"mode,omitempty"`
	Modified int64             `json:"modified,omitempty"`
}

type ownedEnvironment struct {
	ownedFile
	Size  int      `json:"size"`
	Names []string `json:"names"`
}

// cleanupScope uses the same relative path base as Compose. A project may use
// files elsewhere, but this preview cannot prove their references.
func cleanupScope(paths []string) ([]string, error) {
	if len(paths) == 0 || slices.Contains(paths, "") {
		return nil, errors.New("supply one or more non-empty Compose paths with -f")
	}
	project, err := filepath.Abs(filepath.Dir(paths[0]))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		dir, err := filepath.Abs(filepath.Dir(path))
		if err != nil || dir != project {
			return nil, errors.New("cleanup preview requires Compose files in the same project directory")
		}
		name := filepath.Base(path)
		if !composeFileName(name) || slices.Contains(names, name) {
			return nil, errors.New("cleanup preview requires distinct regular Compose files")
		}
		names = append(names, name)
	}
	return names, nil
}

func trackGeneratedFiles(project composeProject, fragment []byte, files []preset.File) (cleanupRecord, error) {
	if len(files) == 0 {
		return cleanupRecord{}, nil
	}
	record := cleanupRecord{Compose: []string{project.target.name}}
	if project.base != nil {
		record.Compose = []string{project.base.name, project.target.name}
	}
	services, err := cleanupServices(fragment)
	if err != nil || len(services) == 0 {
		return cleanupRecord{}, err
	}
	for name := range services {
		record.Services = append(record.Services, name)
	}
	slices.Sort(record.Services)
	for _, file := range files {
		record.Files = append(record.Files, ownedFile{Path: file.Path, Hash: sha256.Sum256(file.Data)})
	}
	return record, nil
}

func writeCleanupRecord(root *os.Root, record cleanupRecord, created *[]string) error {
	if len(record.Files) == 0 && record.Env == nil {
		return nil
	}
	for i, file := range record.Files {
		info, err := root.Lstat(filepath.FromSlash(file.Path))
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("cannot establish provenance for a generated file")
		}
		record.Files[i].Mode = info.Mode()
		record.Files[i].Modified = info.ModTime().UnixNano()
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := createParents(root, cleanupRecordsDir, created); err != nil {
		return err
	}
	if err := writeNew(root, filepath.Join(cleanupRecordsDir, rand.Text()+".json"), data, 0o600, created, nil); err != nil {
		return fmt.Errorf("record cleanup provenance: %w", err)
	}
	return nil
}

func cleanupRecordFiles(root *os.Root) ([]os.DirEntry, error) {
	info, err := root.Lstat(cleanupRecordsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() {
		return nil, errors.New("cannot read the RDT cleanup records directory")
	}
	dir, err := root.Open(cleanupRecordsDir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.ReadDir(-1)
}

func cleanupServices(data []byte) (map[string]yaml.Node, error) {
	mapping, err := parseMapping(bytes.TrimPrefix(data, bom))
	if err != nil {
		return nil, errors.New("cannot read services for cleanup provenance")
	}
	services, _, err := serviceDefinitions(mapping)
	return services, err
}
