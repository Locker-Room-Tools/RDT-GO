package add

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"rdt/internal/history"
	"rdt/internal/preset"
	"rdt/internal/projecterror"
)

type FailureKind = projecterror.Kind

const (
	InputFailure               = projecterror.InvalidArguments
	CatalogFailure FailureKind = "catalog_error"
	PresetFailure  FailureKind = "preset_error"
	ProjectFailure FailureKind = "project_error"
	ApplyFailure   FailureKind = "apply_error"
)

type Failure = projecterror.Error

// Conflict keeps recovery advice separate from the stable diagnostic message.
type Conflict struct {
	Message string
	Hint    string
}

func (c *Conflict) Error() string { return c.Message }

// ChangeStatus identifies a plan or a committed project update.
type ChangeStatus string

const (
	Planned ChangeStatus = "planned"
	Applied ChangeStatus = "applied"
)

// ChangeResult describes the files affected by an operation.
type ChangeResult struct {
	Status       ChangeStatus  `json:"status"`
	ProjectDir   string        `json:"project_dir"`
	Files        []FileChange  `json:"files"`
	Diff         string        `json:"diff,omitempty"`
	FileDiffs    []string      `json:"-"` // Redacted sections in Files order for interactive add previews.
	Network      string        `json:"network,omitempty"`
	DataMount    *DataMount    `json:"data_mount,omitempty"`
	Ports        []PortMapping `json:"ports,omitempty"`
	PortWarnings []string      `json:"port_warnings,omitempty"`
	PostAdd      string        `json:"-"`
}

// FileChange identifies an affected file relative to the project directory.
type FileChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

func finishChange(project composeProject, outputPath string, merged []byte, edits []composeEdit, files []preset.File, options Options, dryRun, secret bool, confirm func(ChangeResult) (bool, error), operation history.Operation, records ...cleanupRecord) (ChangeResult, error) {
	var diff bytes.Buffer
	if dryRun || confirm != nil {
		target := project.target
		writeDiff(&diff, target.name, target.data, edits, target.info != nil, secret)
		// Record boundaries during rendering. File contents can resemble diff headers.
		ends := []int{diff.Len()}
		for _, file := range files {
			writeDiff(&diff, file.Path, nil, []composeEdit{{data: file.Data}}, false, secret)
			ends = append(ends, diff.Len())
		}
		if confirm != nil {
			show := confirm
			confirm = func(plan ChangeResult) (bool, error) {
				start := 0
				for _, end := range ends {
					plan.FileDiffs = append(plan.FileDiffs, plan.Diff[start:end])
					start = end
				}
				return show(plan)
			}
		}
	}
	entry := historyEntry(operation, project.target, len(files)+1, edits)
	return finishProjectChange(project, outputPath, merged, files, options, dryRun, secret, diff.String(), confirm, entry, records...)
}

func finishProjectChange(project composeProject, outputPath string, merged []byte, files []preset.File, options Options, dryRun, secret bool, diff string, confirm func(ChangeResult) (bool, error), entry history.Entry, records ...cleanupRecord) (ChangeResult, error) {
	target := project.target
	action := "create"
	if target.info != nil {
		action = "update"
	}
	result := ChangeResult{
		ProjectDir: filepath.ToSlash(filepath.Dir(filepath.Clean(outputPath))),
		Files:      make([]FileChange, 0, len(files)+1),
		Network:    options.Network,
	}
	if options.Mount.Kind != "" {
		result.DataMount = &options.Mount
	}
	if options.portPlan != nil {
		result.Ports = options.portPlan.mappings
		result.PortWarnings = options.portPlan.warnings
	}
	result.Files = append(result.Files, FileChange{Path: target.name, Action: action})
	for _, file := range files {
		result.Files = append(result.Files, FileChange{Path: file.Path, Action: "create"})
	}

	if dryRun || confirm != nil {
		result.Status, result.Diff = Planned, diff
		if dryRun {
			return result, nil
		}

		approved, err := confirm(result)
		if err != nil || !approved {
			return result, err
		}

		dir := filepath.Dir(outputPath)
		current, currentErr := os.Stat(dir)
		opened, openedErr := project.root.Stat(".")
		if currentErr != nil || openedErr != nil || !os.SameFile(current, opened) {
			return ChangeResult{}, &Failure{Kind: ApplyFailure, Err: errors.New("the Compose project directory changed after preview")}
		}
		result.Status, result.Diff = "", ""
	}

	if options.portPlan != nil {
		if err := options.portPlan.recheck(); err != nil {
			return result, &Failure{Kind: ApplyFailure, Err: err}
		}
	}
	applied, err := apply(project.root, target, project.base, merged, files, secret, entry, project.write, records...)
	if applied {
		result.Status = Applied
	}
	if err != nil {
		return result, &Failure{Kind: ApplyFailure, Err: err}
	}
	return result, nil
}
