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
	plan, err := project.planBatch(presetDir, requests, options, checkReferences)
	if err != nil {
		return ChangeResult{}, err
	}
	change, err := finishChange(project, paths.Output, plan.merged, plan.edits, plan.files, options, dryRun, plan.secret, nil, history.Batch, plan.records...)
	if err == nil && change.Status == Applied {
		change.PostAdd = strings.Join(plan.postAdd, "\n\n")
	}
	return change, err
}

type batchPlan struct {
	merged  []byte
	edits   []composeEdit
	files   []preset.File
	records []cleanupRecord
	postAdd []string
	secret  bool
}

func (project composeProject) planBatch(presetDir string, requests []PresetRequest, options Options, checkReferences bool) (batchPlan, error) {
	var plan batchPlan
	combined := &yaml.Node{Kind: yaml.MappingNode}
	sections := make(map[string]*yaml.Node)
	aliases := batchAliasBudget{nodes: 10_000, bytes: 1 << 20}
	for _, request := range requests {
		loaded, err := preset.Load(request.ID, presetDir)
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: err}
		}
		result, err := loaded.Render(request.Overrides)
		guidance := loaded.PostAdd()
		if err == nil && request.AutoPort && options.portPlan != nil {
			result, err = options.portPlan.selectPort(loaded, request.Overrides, result, true, nil)
		}
		loaded.Close()
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: err}
		}
		plan.secret = plan.secret || result.HasSecrets
		incoming, err := validateFragment(result.Compose)
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
		}
		incoming, err = aliases.expand(incoming)
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
		}
		if options.portPlan != nil {
			var model map[string]any
			if err := incoming.Decode(&model); err != nil {
				return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
			}
			services, _ := model["services"].(map[string]any)
			options.portPlan.reserve(configuredPorts(services))
		}
		if err := appendBatchFragment(combined, sections, incoming); err != nil {
			return batchPlan{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, plan.secret)}
		}
		if len(result.Files) != 0 && project.root != nil {
			record, err := trackGeneratedFiles(project, result.Compose, result.Files)
			if err != nil {
				return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
			}
			plan.records = append(plan.records, record)
		}
		plan.files = append(plan.files, result.Files...)
		if guidance != "" {
			plan.postAdd = append(plan.postAdd, guidance)
		}
	}

	fragment, err := yaml.Marshal(combined)
	if err != nil {
		return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
	}
	merged, edits, err := mergeComposeMapping(project.target.data, fragment, combined, project.base, "")
	if err != nil {
		return batchPlan{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, plan.secret)}
	}
	if checkReferences {
		if err := project.checkBundleReferences(merged); err != nil {
			return batchPlan{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, plan.secret)}
		}
	}
	if err := project.checkBatchPorts(merged, sections["services"]); err != nil {
		return batchPlan{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, plan.secret)}
	}
	if err := checkArtifacts(project.root, project.target.name, plan.files); err != nil {
		return batchPlan{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	plan.merged, plan.edits = merged, edits
	return plan, nil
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
