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
// Name and References select instance identity and dependencies in version 2 bundles.
type PresetRequest struct {
	instances  *preset.InstanceCatalog
	ID         string
	Name       string
	Overrides  map[string]any
	References map[string]string
	AutoPort   bool
	CatalogDir string // Resolved directory for a namespaced ID.
	SourceURL  string // Stable remote catalog identity, independent of its pin.
	Revision   string // Resolved source revision, when available.
	Integrity  string // Resolved source integrity proof, when available.
}

// RunBatch plans or applies ordered preset requests as one project update.
func RunBatch(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun bool) (ChangeResult, error) {
	return runBatch(paths, presetDir, requests, dryRun, false)
}

func runBatch(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun, checkReferences bool) (ChangeResult, error) {
	return planAndRunBatch(paths, presetDir, requests, dryRun, checkReferences, nil)
}

// RunBundleConfirmed previews one bundle transaction and applies that same plan if approved.
func RunBundleConfirmed(paths ComposeFiles, presetDir string, requests []PresetRequest, confirm func(ChangeResult) (bool, error)) (ChangeResult, error) {
	return planAndRunBatch(paths, presetDir, requests, false, true, confirm)
}

func planAndRunBatch(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun, checkReferences bool, confirm func(ChangeResult) (bool, error)) (ChangeResult, error) {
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
	change, err := finishChange(project, paths.Output, plan.merged, plan.edits, plan.files, options, dryRun, plan.secret, confirm, history.Batch, plan.records...)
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
	requests, bindings, err := resolveInstanceBindings(requests, presetDir)
	if err != nil {
		return batchPlan{}, &Failure{Kind: InputFailure, Err: err}
	}
	combined := &yaml.Node{Kind: yaml.MappingNode}
	sections := make(map[string]*yaml.Node)
	aliases := batchAliasBudget{nodes: 10_000, bytes: 1 << 20}
	var instances instanceResources
	for _, request := range requests {
		binding := bindings[request.Name]
		overrides := request.Overrides
		if bindings != nil {
			overrides = binding.overrides
		}
		result, guidance, err := renderBatchPreset(request, presetDir, overrides, options.portPlan)
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: err}
		}
		plan.secret = plan.secret || result.HasSecrets
		incoming, err := batchPresetFragment(result.Compose, &aliases)
		if err != nil {
			return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
		}
		if bindings != nil {
			if err := instances.record(request, binding, incoming); err != nil {
				return batchPlan{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, plan.secret)}
			}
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
	if bindings != nil {
		if err := instances.checkProject(project); err != nil {
			return batchPlan{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, plan.secret)}
		}
	}
	if checkReferences || bindings != nil {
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

func renderBatchPreset(request PresetRequest, presetDir string, overrides map[string]any, ports *portPlanner) (preset.Result, string, error) {
	loaded, err := loadBatchPreset(request, presetDir)
	if err != nil {
		return preset.Result{}, "", err
	}
	defer loaded.Close()
	result, err := loaded.Render(overrides)
	if err == nil && request.AutoPort && ports != nil {
		result, err = ports.selectPort(loaded, overrides, result, true, nil)
	}
	return result, loaded.PostAdd(overrides), err
}

func batchPresetFragment(fragment []byte, aliases *batchAliasBudget) (*yaml.Node, error) {
	incoming, err := validateFragment(fragment)
	if err != nil {
		return nil, err
	}
	return aliases.expand(incoming)
}

func loadBatchPreset(request PresetRequest, dir string) (*preset.Loaded, error) {
	id := request.ID
	if request.CatalogDir != "" {
		dir = request.CatalogDir
		_, id, _ = strings.Cut(id, "/")
	}
	if request.Name != "" {
		if request.instances == nil {
			return nil, errors.New("missing named preset catalog")
		}
		return request.instances.Load(id, request.Name)
	}
	return preset.Load(id, dir)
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
