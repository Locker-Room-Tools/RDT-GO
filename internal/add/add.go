package add

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"rdt/internal/history"
	"rdt/internal/preset"
)

// ValidatePreset checks a preset independently of any project.
func ValidatePreset(id, presetDir string, overrides map[string]any) error {
	result, err := preset.Render(id, presetDir, overrides)
	if err != nil {
		return &Failure{Kind: PresetFailure, Err: err}
	}

	if _, err := validateFragment(result.Compose); err != nil {
		return &Failure{Kind: PresetFailure, Err: safeComposeError(err, result.HasSecrets)}
	}
	return nil
}

type ComposeFiles struct {
	NoHistory bool // Only additive preset generation can skip the journal.
	Output    string
	Base      string
}

// Options selects project settings for a preset addition. Zero values keep the preset defaults.
type Options struct {
	Network       string
	Mount         DataMount
	ContainerName *string
	CPUs          *string
	Memory        *string
	Healthcheck   HealthcheckTimings
	Dependencies  []StartupDependency
	AutoPort      bool
	PortChoice    *uint16
	portPlan      *portPlanner
}

// Run plans or applies an addition and returns its affected files.
func Run(paths ComposeFiles, id, presetDir string, overrides map[string]any, options Options, dryRun bool) (ChangeResult, error) {
	loaded, err := preset.Load(id, presetDir)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: PresetFailure, Err: err}
	}
	defer loaded.Close()

	return runAdd(paths, loaded, overrides, options, dryRun, nil)
}

// RunConfirmed applies the plan shown to the caller only if the caller approves it.
func RunConfirmed(paths ComposeFiles, loaded *preset.Loaded, overrides map[string]any, options Options, confirm func(ChangeResult) (bool, error)) (ChangeResult, error) {
	if confirm == nil {
		return ChangeResult{}, errors.New("approval is required for a confirmed addition")
	}
	return runAdd(paths, loaded, overrides, options, false, confirm)
}

func runAdd(paths ComposeFiles, loaded *preset.Loaded, overrides map[string]any, options Options, dryRun bool, confirm func(ChangeResult) (bool, error)) (ChangeResult, error) {
	if err := options.Mount.validate(loaded); err != nil {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: err}
	}
	fields, err := options.serviceFields()
	if err != nil {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: err}
	}
	healthcheckFields, err := options.Healthcheck.fields()
	if err != nil {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: err}
	}
	if err := validateStartupDependencies(options.Dependencies); err != nil {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: err}
	}
	result, err := loaded.Render(overrides)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: PresetFailure, Err: err}
	}

	project, err := paths.open()
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()

	if loaded.IsBuiltin() && (options.AutoPort || confirm != nil) {
		options.portPlan = project.planPorts()
		result, err = options.portPlan.selectPort(loaded, overrides, result, options.AutoPort, options.PortChoice)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
		}
	}

	if len(fields) != 0 || len(healthcheckFields) != 0 || len(options.Dependencies) != 0 {
		result.Compose, err = setPresetServiceFields(result.Compose, fields, healthcheckFields, options.Dependencies...)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, result.HasSecrets)}
		}
	}

	if network := options.Network; network != "" {
		networks, err := project.declaredResources("networks")
		if err != nil {
			return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
		}
		if !slices.Contains(networks, network) {
			return ChangeResult{}, &Failure{Kind: InputFailure, Err: fmt.Errorf("unknown Compose network %q in the selected Compose files", network)}
		}
		result.Compose, err = selectNetwork(result.Compose, network, project.base != nil)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, result.HasSecrets)}
		}
	}
	var newDataVolume string
	if mount := options.Mount; mount.Kind != "" {
		var reuse bool
		if mount.Kind == VolumeMount {
			volumes, err := project.declaredResources("volumes")
			if err != nil {
				return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
			}
			reuse = slices.Contains(volumes, mount.Source)
			if !reuse {
				newDataVolume = mount.Source
			}
		}
		result.Compose, err = selectDataMount(result.Compose, dataTargets[loaded.ID()], mount, reuse)
		if err != nil {
			return ChangeResult{}, &Failure{Kind: PresetFailure, Err: safeComposeError(err, result.HasSecrets)}
		}
	}

	target := project.target
	merged, edits, err := mergeCompose(target.data, result.Compose, project.base, newDataVolume)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, result.HasSecrets)}
	}

	if len(options.Dependencies) != 0 {
		if err := project.checkStartupDependencies(merged, options.Dependencies); err != nil {
			return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: safeComposeError(err, result.HasSecrets)}
		}
	}

	if err := checkArtifacts(project.root, target.name, result.Files); err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	record, err := trackGeneratedFiles(project, result.Compose, result.Files)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: PresetFailure, Err: err}
	}
	change, err := finishChange(project, paths.Output, merged, edits, result.Files, options, dryRun, result.HasSecrets, confirm, history.Add, record)
	if err == nil && change.Status == Applied {
		change.PostAdd = loaded.PostAdd(overrides)
	}
	return change, err
}

type composeProject struct {
	write  writeOptions
	root   *os.Root
	target composeSnapshot
	base   *composeSnapshot
}

func (paths ComposeFiles) open() (_ composeProject, err error) {
	path := filepath.Clean(paths.Output)
	basePath := filepath.Clean(paths.Base)
	if paths.Base != "" {
		baseDir, err := filepath.Abs(filepath.Dir(basePath))
		if err != nil {
			return composeProject{}, err
		}
		outputDir, err := filepath.Abs(filepath.Dir(path))
		if err != nil {
			return composeProject{}, err
		}
		if baseDir != outputDir {
			return composeProject{}, errors.New("base and override must be in the same project directory")
		}
	}

	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return composeProject{}, fmt.Errorf("open Compose project directory: %w", err)
	}
	defer func() {
		if err != nil {
			_ = root.Close()
		}
	}()

	target, err := readCompose(root, filepath.Base(path))
	if err != nil {
		return composeProject{}, err
	}

	var base *composeSnapshot
	if paths.Base != "" {
		file, err := readCompose(root, filepath.Base(basePath))
		if err != nil {
			return composeProject{}, fmt.Errorf("read base Compose: %w", err)
		}
		if file.info == nil {
			return composeProject{}, fmt.Errorf("base Compose %q does not exist", file.name)
		}
		if file.name == lockName || file.name == target.name || (target.info != nil && os.SameFile(file.info, target.info)) {
			return composeProject{}, errors.New("base and override must be distinct Compose files")
		}
		base = &file
	}

	return composeProject{root: root, target: target, base: base, write: writeOptions{noHistory: paths.NoHistory}}, nil
}

func safeComposeError(err error, secret bool) error {
	if err != nil && secret {
		return errors.New("cannot process Compose for a secret-bearing preset")
	}
	return err
}

type composeSnapshot struct {
	name string
	data []byte
	info os.FileInfo
}

var errNonRegularCompose = errors.New("expected a regular file at the Compose path")

func readCompose(root *os.Root, name string) (composeSnapshot, error) {
	snapshot := composeSnapshot{name: name}
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return snapshot, nil
	}
	if err != nil {
		return snapshot, fmt.Errorf("inspect Compose: %w", err)
	}
	if !info.Mode().IsRegular() {
		return snapshot, errNonRegularCompose
	}

	data, err := root.ReadFile(name)
	if err != nil {
		return snapshot, fmt.Errorf("read Compose: %w", err)
	}
	snapshot.data, snapshot.info = data, info
	return snapshot, nil
}
