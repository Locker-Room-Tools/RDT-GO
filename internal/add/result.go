package add

import (
	"bytes"
	"path/filepath"

	"rdt/internal/preset"
)

// FailureKind identifies the operation stage that failed.
type FailureKind string

const (
	InputFailure   FailureKind = "invalid_arguments"
	CatalogFailure FailureKind = "catalog_error"
	PresetFailure  FailureKind = "preset_error"
	ProjectFailure FailureKind = "project_error"
	ApplyFailure   FailureKind = "apply_error"
)

// Failure preserves the original message and cause for callers.
type Failure struct {
	Kind FailureKind
	Err  error
}

func (f *Failure) Error() string { return f.Err.Error() }

func (f *Failure) Unwrap() error { return f.Err }

// ChangeStatus identifies a plan or a committed project update.
type ChangeStatus string

const (
	Planned ChangeStatus = "planned"
	Applied ChangeStatus = "applied"
)

// ChangeResult describes the files affected by an operation.
type ChangeResult struct {
	Status     ChangeStatus `json:"status"`
	ProjectDir string       `json:"project_dir"`
	Files      []FileChange `json:"files"`
	Diff       string       `json:"diff,omitempty"`
}

// FileChange identifies an affected file relative to the project directory.
type FileChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

func finishChange(project composeProject, outputPath string, merged []byte, edits []insertion, files []preset.File, dryRun, secret bool) (ChangeResult, error) {
	var diff bytes.Buffer
	if dryRun {
		target := project.target
		writeDiff(&diff, target.name, target.data, edits, target.info != nil, secret)
		for _, file := range files {
			writeDiff(&diff, file.Path, nil, []insertion{{0, file.Data}}, false, secret)
		}
	}
	return finishProjectChange(project, outputPath, merged, files, dryRun, secret, diff.String())
}

func finishProjectChange(project composeProject, outputPath string, merged []byte, files []preset.File, dryRun, secret bool, diff string) (ChangeResult, error) {
	target := project.target
	action := "create"
	if target.info != nil {
		action = "update"
	}
	result := ChangeResult{
		ProjectDir: filepath.ToSlash(filepath.Dir(filepath.Clean(outputPath))),
		Files:      make([]FileChange, 0, len(files)+1),
	}
	result.Files = append(result.Files, FileChange{Path: target.name, Action: action})
	for _, file := range files {
		result.Files = append(result.Files, FileChange{Path: file.Path, Action: "create"})
	}

	if dryRun {
		result.Status, result.Diff = Planned, diff
		return result, nil
	}

	applied, err := apply(project.root, target, project.base, merged, files, secret)
	if applied {
		result.Status = Applied
	}
	if err != nil {
		return result, &Failure{Kind: ApplyFailure, Err: err}
	}
	return result, nil
}
