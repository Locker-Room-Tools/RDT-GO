package add

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"rdt/internal/history"
	"rdt/internal/preset"
)

// PresetRequest holds a preset and its own parameter overrides.
type PresetRequest struct {
	ID        string
	Overrides map[string]any
	AutoPort  bool
}

// RunBatch plans or applies ordered preset requests as one project update.
func RunBatch(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun bool) (ChangeResult, error) {
	return runBatch(paths, presetDir, requests, dryRun, false)
}

func runBatch(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun, checkReferences bool) (ChangeResult, error) {
	if len(requests) == 0 {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: errors.New("supply at least one preset")}
	}
	project, err := paths.open()
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()

	var options Options
	if slices.ContainsFunc(requests, func(request PresetRequest) bool { return request.AutoPort }) {
		options.portPlan = project.planPorts()
	}
	combined := &yaml.Node{Kind: yaml.MappingNode}
	sections := make(map[string]*yaml.Node)
	aliases := batchAliasBudget{nodes: 10_000, bytes: 1 << 20}
	var files []preset.File
	var records []cleanupRecord
	var postAdd []string
	var secret bool
	for _, request := range requests {
		loaded, err := preset.Load(request.ID, presetDir)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: err}
		}
		result, err := loaded.Render(request.Overrides)
		guidance := loaded.PostAdd()
		if err == nil && request.AutoPort {
			result, err = options.portPlan.selectPort(loaded, request.Overrides, result, true, nil)
		}
		loaded.Close()
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: err}
		}
		secret = secret || result.HasSecrets
		incoming, err := validateFragment(result.Compose)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, secret)}
		}
		incoming, err = aliases.expand(incoming)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, secret)}
		}
		if options.portPlan != nil {
			var model map[string]any
			if err := incoming.Decode(&model); err != nil {
				return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, secret)}
			}
			services, _ := model["services"].(map[string]any)
			options.portPlan.reserve(configuredPorts(services))
		}
		if err := appendBatchFragment(combined, sections, incoming); err != nil {
			return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, secret)}
		}
		if len(result.Files) != 0 {
			record, err := trackGeneratedFiles(project, result.Compose, result.Files)
			if err != nil {
				return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, secret)}
			}
			records = append(records, record)
			files = append(files, result.Files...)
		}
		if guidance != "" {
			postAdd = append(postAdd, guidance)
		}
	}

	fragment, err := yaml.Marshal(combined)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, secret)}
	}
	merged, edits, err := mergeComposeMapping(project.target.data, fragment, combined, project.base, "")
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, secret)}
	}
	if checkReferences {
		if err := project.checkBundleReferences(merged); err != nil {
			return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, secret)}
		}
	}
	if err := project.checkBatchPorts(merged, sections["services"]); err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, secret)}
	}
	if err := checkArtifacts(project.root, project.target.name, files); err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	change, err := finishChange(project, paths.Output, merged, edits, files, options, dryRun, secret, nil, history.Batch, records...)
	if err == nil && change.Status == Applied {
		change.PostAdd = strings.Join(postAdd, "\n\n")
	}
	return change, err
}

func appendBatchFragment(combined *yaml.Node, sections map[string]*yaml.Node, incoming *yaml.Node) error {
	return eachEntry(incoming, func(key, entries *yaml.Node) error {
		section := sections[key.Value]
		if section == nil {
			sections[key.Value] = entries
			combined.Content = append(combined.Content, key, entries)
			return nil
		}
		if err := checkEntryConflicts(key.Value, section, entries); err != nil {
			return fmt.Errorf("preset batch: %w", err)
		}
		if entries.Tag != section.Tag {
			return fmt.Errorf("cannot combine preset sections %q with different YAML tags", key.Value)
		}
		section.Content = append(section.Content, entries.Content...)
		return nil
	})
}
