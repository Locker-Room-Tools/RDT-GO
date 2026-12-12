package add

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"rdt/internal/history"
	"rdt/internal/preset"
)

// BundleInput describes a bundle source and its Compose project.
// Load must read the supplied canonical path and resolve the selected profile
// on every call.
type BundleInput struct {
	Diff      bool
	Paths     ComposeFiles
	Path      string
	Profile   string
	PresetDir string
	Load      func(path string) ([]PresetRequest, error)
}

type BundlePlanStatus string

const (
	BundleCreate     BundlePlanStatus = "create"
	BundleUnchanged  BundlePlanStatus = "unchanged"
	BundleUpdate     BundlePlanStatus = "update"
	BundleManualEdit BundlePlanStatus = "manual_edit"
	BundleConflict   BundlePlanStatus = "conflict"
	BundleRemoved    BundlePlanStatus = "removed"
)

// BundlePlan is the redacted projection of the desired and observed resources.
type BundlePlan struct {
	Resources []BundlePlanResource `json:"resources"`
}

type BundlePlanResource struct {
	Diff   string           `json:"diff,omitempty"`
	Kind   string           `json:"kind"`
	Target string           `json:"target"`
	Status BundlePlanStatus `json:"status"`
	Reason string           `json:"reason"`
}

func (plan BundlePlan) HasDrift() bool {
	for _, resource := range plan.Resources {
		if resource.Status != BundleUnchanged {
			return true
		}
	}
	return false
}

// PlanBundle renders the selected bundle and compares it with the project and
// its committed ownership baseline. Preview never opens a writable journal.
func PlanBundle(input BundleInput) (BundlePlan, error) {
	project, err := input.Paths.open()
	if err != nil {
		return BundlePlan{}, err
	}
	defer project.root.Close()
	journal, err := history.Open(project.root, false)
	if err != nil {
		return BundlePlan{}, err
	}
	defer journal.Close()
	if err := checkPendingManagedPlan(journal); err != nil {
		return BundlePlan{}, err
	}
	plan, err := project.planBundle(input, journal)
	if err != nil {
		return BundlePlan{}, err
	}
	if err := checkPendingManagedPlan(journal); err != nil {
		return BundlePlan{}, err
	}
	if input.Diff && plan.canPrepare() {
		plan.describeImageChanges()
	}
	return plan.report, nil
}

// The structured plan already describes file and volume additions. Only
// display validated image literals from built-ins. An earlier custom template
// may have embedded a secret even if the current version no longer declares it.
func (plan *compiledBundlePlan) describeImageChanges() {
	for i, resource := range plan.resources {
		if resource.kind != "service" || (resource.status != BundleUpdate && resource.status != BundleCreate) {
			continue
		}
		next, err := lookup(resource.node, "image")
		if err != nil || next == nil {
			continue
		}
		row := &plan.report.Resources[i]
		if resource.redact || !resource.builtin {
			row.Diff = "+ image: <redacted>"
			if resource.status == BundleUpdate {
				row.Diff = "- image: <redacted>\n" + row.Diff
			}
			continue
		}
		if !managedLiteralImage(next) {
			continue
		}
		if resource.status == BundleUpdate {
			current, err := bundleComposeResource(plan.current, resource.kind, resource.name)
			if err != nil || current == nil {
				continue
			}
			old, err := lookup(current, "image")
			if err != nil || !managedLiteralImage(old) {
				continue
			}
			row.Diff = "- image: " + old.Value + "\n"
		}
		row.Diff += "+ image: " + next.Value
	}
}

func checkPendingManagedPlan(journal *history.Journal) error {
	entries, err := journal.Entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Status == history.Pending && entry.Operation == history.BundleApply {
			return errors.New("a managed bundle apply needs recovery. Run rdt history before planning")
		}
	}
	return nil
}

type compiledBundlePlan struct {
	report           BundlePlan
	source, profile  string
	compose          string
	desired, current *yaml.Node
	files            []preset.File
	resources        []compiledBundleResource
	previous         history.ManagedBundle
	changes          managedChanges
	secret           bool
}

type compiledBundleResource struct {
	kind, name          string
	binding             string
	revision, integrity string
	status              BundlePlanStatus
	reason              string
	current, desired    []byte
	node                *yaml.Node
	redact, builtin     bool
}

func (project composeProject) renderBundleInput(input BundleInput) (compiledBundlePlan, *instanceResources, error) {
	source, err := canonicalBundlePath(input.Path)
	if err != nil || input.Path == "" || input.Load == nil {
		return compiledBundlePlan{}, nil, errors.New("cannot identify the bundle source")
	}
	before, err := os.Stat(source)
	if err != nil || !before.Mode().IsRegular() {
		return compiledBundlePlan{}, nil, errors.New("the bundle source must be a regular file")
	}
	if (project.target.info != nil && os.SameFile(before, project.target.info)) ||
		(project.base != nil && os.SameFile(before, project.base.info)) {
		return compiledBundlePlan{}, nil, &Failure{Kind: InputFailure, Err: errors.New("the bundle source and Compose files must be distinct")}
	}
	requests, err := input.Load(source)
	if err != nil {
		return compiledBundlePlan{}, nil, err
	}
	afterPath, err := canonicalBundlePath(input.Path)
	if err != nil || afterPath != source {
		return compiledBundlePlan{}, nil, errors.New("the bundle source path changed during planning")
	}
	after, err := os.Stat(source)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return compiledBundlePlan{}, nil, errors.New("the bundle source changed during planning")
	}
	if len(requests) == 0 {
		return compiledBundlePlan{}, nil, errors.New("bundle needs at least one preset")
	}
	plan := compiledBundlePlan{source: source, profile: input.Profile, compose: project.target.name}
	instances, err := plan.render(requests, input.PresetDir)
	if err != nil {
		return compiledBundlePlan{}, nil, err
	}
	plan.current, err = parseMapping(project.target.data)
	if err != nil {
		return compiledBundlePlan{}, nil, errors.New("cannot inspect target Compose resource identities")
	}
	return plan, instances, nil
}

func (project composeProject) planBundle(input BundleInput, journal *history.Journal) (compiledBundlePlan, error) {
	plan, instances, err := project.renderBundleInput(input)
	if err != nil {
		return compiledBundlePlan{}, err
	}
	var base *yaml.Node
	if project.base != nil {
		base, err = parseMapping(project.base.data)
		if err != nil {
			return compiledBundlePlan{}, errors.New("cannot inspect base Compose resource identities")
		}
	}
	if err := plan.classify(project.root, base, journal); err != nil {
		return compiledBundlePlan{}, err
	}
	if plan.canPrepare() {
		if err := checkBundleInstances(plan, instances, base); err != nil {
			plan.addProjectConflict("named instances conflict with the selected Compose project")
		} else {
			plan.changes, err = prepareManagedChanges(project, plan)
			if err != nil {
				plan.addProjectConflict("planned changes fail Compose or output path validation")
			}
		}
	}
	return plan, nil
}

func canonicalBundlePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func (plan *compiledBundlePlan) render(requests []PresetRequest, presetDir string) (*instanceResources, error) {
	requests, bindings, err := resolveInstanceBindings(requests, presetDir)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve bundle preset instances: %w", err)
	}
	plan.desired = &yaml.Node{Kind: yaml.MappingNode}
	sections := make(map[string]*yaml.Node)
	aliases := batchAliasBudget{nodes: 10_000, bytes: 1 << 20}
	var instances *instanceResources
	if bindings != nil {
		instances = &instanceResources{}
	}
	for index, request := range requests {
		identity, directory, err := managedPresetSource(request, presetDir)
		if err != nil {
			return nil, fmt.Errorf("cannot identify the source of bundle preset %d", index+1)
		}
		binding := bindings[request.Name]
		overrides := request.Overrides
		if bindings != nil {
			overrides = binding.overrides
		}
		if request.CatalogDir != "" {
			request.CatalogDir = directory
		}
		result, _, err := renderBatchPreset(request, directory, overrides, nil)
		if err != nil {
			return nil, fmt.Errorf("cannot render bundle preset %d", index+1)
		}
		incoming, err := batchPresetFragment(result.Compose, &aliases)
		if err != nil {
			return nil, fmt.Errorf("invalid Compose resources in bundle preset %d", index+1)
		}
		if instances != nil {
			if err := instances.record(request, binding, incoming); err != nil {
				return nil, fmt.Errorf("invalid named instance in bundle preset %d", index+1)
			}
		}
		if err := plan.collectResources(request, identity, result, incoming, directory == ""); err != nil {
			return nil, fmt.Errorf("cannot identify resources in bundle preset %d", index+1)
		}
		if err := appendBatchFragment(plan.desired, sections, incoming); err != nil {
			return nil, errors.New("bundle presets declare overlapping or incompatible Compose resources")
		}
	}
	slices.SortFunc(plan.resources, func(left, right compiledBundleResource) int {
		return cmp.Or(cmp.Compare(left.kind, right.kind), cmp.Compare(left.name, right.name))
	})
	return instances, nil
}

func managedPresetSource(request PresetRequest, presetDir string) (string, string, error) {
	if request.instances != nil {
		presetDir = request.instances.Directory()
	}
	binding := request.Name + "\x00" + request.ID + "\x00"
	if request.CatalogDir != "" {
		presetDir = request.CatalogDir
	}
	if presetDir == "" {
		return binding + "builtin", "", nil
	}
	directory, err := canonicalBundlePath(presetDir)
	if err != nil {
		return "", "", err
	}
	if request.SourceURL != "" {
		return binding + "remote\x00" + request.SourceURL, directory, nil
	}
	return binding + "local\x00" + directory, directory, nil
}

func (plan *compiledBundlePlan) collectResources(request PresetRequest, binding string, result preset.Result, incoming *yaml.Node, builtin bool) error {
	resource := compiledBundleResource{
		binding: binding, revision: request.Revision, builtin: builtin,
		integrity: request.Integrity, redact: result.HasSecrets,
	}
	plan.secret = plan.secret || result.HasSecrets
	plan.files = append(plan.files, result.Files...)
	for _, file := range result.Files {
		resource.kind, resource.name, resource.desired = "file", file.Path, file.Data
		plan.resources = append(plan.resources, resource)
	}
	return eachEntry(incoming, func(section, entries *yaml.Node) error {
		return eachEntry(entries, func(key, node *yaml.Node) error {
			desired, err := canonicalBundleValue(node)
			if err != nil {
				return err
			}
			resource.kind, resource.name = strings.TrimSuffix(section.Value, "s"), key.Value
			resource.desired, resource.node = desired, node
			plan.resources = append(plan.resources, resource)
			return nil
		})
	})
}

func (plan *compiledBundlePlan) classify(root *os.Root, base *yaml.Node, journal *history.Journal) error {
	_, instanceID := journal.ManagedIdentity(plan.source, plan.compose, plan.profile)
	bundles, err := journal.ManagedBundles(plan.compose)
	if err != nil {
		return err
	}
	owned := make(map[string]history.ManagedResource)
	foreign := make(map[string]bool)
	for _, bundle := range bundles {
		if bundle.InstanceID == instanceID {
			plan.previous = bundle
			for _, resource := range bundle.Resources {
				owned[resource.Path] = resource
			}
		} else {
			for _, resource := range bundle.Resources {
				foreign[resource.Path] = true
			}
		}
	}

	plan.report.Resources = make([]BundlePlanResource, 0, len(plan.resources)+len(owned))
	for index := range plan.resources {
		resource := &plan.resources[index]
		path := journal.ManagedResourcePath(plan.compose, resource.kind, resource.name)
		baseline := owned[path]
		delete(owned, path)
		resource.status, resource.reason = resource.classify(root, plan, base, journal, instanceID, baseline, foreign[path])
		plan.report.Resources = append(plan.report.Resources, resource.reportRow())
	}
	removed := slices.Collect(maps.Values(owned))
	slices.SortFunc(removed, func(left, right history.ManagedResource) int {
		return cmp.Or(cmp.Compare(left.Kind, right.Kind), cmp.Compare(left.Path, right.Path))
	})
	for _, resource := range removed {
		plan.report.Resources = append(plan.report.Resources, BundlePlanResource{
			Kind: resource.Kind, Target: "<redacted>", Status: BundleRemoved,
			Reason: "the bundle no longer declares this managed resource",
		})
	}
	return nil
}

func (resource compiledBundleResource) reportRow() BundlePlanResource {
	target := resource.name
	if resource.redact {
		target = "<redacted>"
	}
	return BundlePlanResource{Kind: resource.kind, Target: target, Status: resource.status, Reason: resource.reason}
}

func (resource *compiledBundleResource) classify(root *os.Root, plan *compiledBundlePlan, base *yaml.Node, journal *history.Journal, instanceID string, baseline history.ManagedResource, foreign bool) (BundlePlanStatus, string) {
	if foreign {
		return BundleConflict, "the target belongs to a different managed bundle or profile"
	}
	managed := baseline.Path != ""
	if managed && baseline.InstanceID != journal.ManagedInstance(instanceID, resource.binding) {
		return BundleConflict, "the managed preset instance has changed"
	}
	var current *yaml.Node
	var exists bool
	var err error
	if resource.kind == "file" {
		resource.current, exists, err = readBundleArtifact(root, resource.name)
	} else {
		var baseNode *yaml.Node
		baseNode, err = bundleComposeResource(base, resource.kind, resource.name)
		if err == nil && baseNode != nil {
			return BundleConflict, "the base Compose file already declares this resource"
		}
		if err == nil {
			current, err = bundleComposeResource(plan.current, resource.kind, resource.name)
		}
		exists = current != nil
		if err == nil && exists && managed {
			resource.current, err = canonicalBundleValue(current)
		}
	}
	if err != nil {
		return BundleConflict, "the local resource identity or content could not be verified"
	}
	if !managed {
		if exists {
			return BundleConflict, "an unmanaged resource already occupies the target"
		}
		return BundleCreate, "the target is absent"
	}
	if !exists {
		return BundleManualEdit, "the managed resource is missing locally"
	}
	fingerprint := journal.ManagedFingerprint(plan.compose, resource.kind, resource.name, resource.current)
	if baseline.Fingerprint != fingerprint {
		return BundleManualEdit, "local content differs from the last managed version"
	}
	if bytes.Equal(resource.current, resource.desired) {
		return BundleUnchanged, "local and desired content match the last managed version"
	}
	if resource.kind == "service" && managedServiceUpdate(current, resource.node) {
		return BundleUpdate, "the bundle changes the image of an unmodified managed service"
	}
	return BundleConflict, "the bundle changes a managed resource in an unsupported way"
}

func bundleComposeResource(root *yaml.Node, kind, name string) (*yaml.Node, error) {
	if root == nil {
		return nil, nil
	}
	section, err := lookup(root, kind+"s")
	if err != nil || section == nil {
		return nil, err
	}
	return lookup(section, name)
}

func readBundleArtifact(root *os.Root, path string) ([]byte, bool, error) {
	name, err := filepath.Localize(path)
	if err != nil {
		return nil, false, err
	}
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err == nil && !info.IsDir() {
			return nil, false, errors.New("artifact has a non-directory parent")
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, false, err
		}
	}
	file, err := readCompose(root, name)
	return file.data, file.info != nil, err
}

// canonicalBundleValue drops presentation details. A mapping's entry order does
// not affect ownership, while the order of sequences and YAML tags does.
func canonicalBundleValue(node *yaml.Node) ([]byte, error) {
	aliases := batchAliasBudget{nodes: 10_000, bytes: 1 << 20}
	copy, err := aliases.expand(node)
	if err != nil {
		return nil, err
	}
	normalizeBundleValue(copy)
	return yaml.Marshal(copy)
}

func normalizeBundleValue(node *yaml.Node) {
	node.Style = 0
	node.HeadComment, node.LineComment, node.FootComment = "", "", ""
	for _, child := range node.Content {
		normalizeBundleValue(child)
	}
	if node.Kind != yaml.MappingNode {
		return
	}
	entries := make([][2]*yaml.Node, len(node.Content)/2)
	for index := range entries {
		entries[index] = [2]*yaml.Node{node.Content[index*2], node.Content[index*2+1]}
	}
	slices.SortStableFunc(entries, func(left, right [2]*yaml.Node) int {
		return cmp.Or(cmp.Compare(left[0].Tag, right[0].Tag), cmp.Compare(left[0].Value, right[0].Value))
	})
	for index, entry := range entries {
		node.Content[index*2], node.Content[index*2+1] = entry[0], entry[1]
	}
}

func (plan compiledBundlePlan) canPrepare() bool {
	var changes bool
	for _, resource := range plan.report.Resources {
		switch resource.Status {
		case BundleCreate, BundleUpdate:
			changes = true
		case BundleConflict, BundleManualEdit:
			return false
		}
	}
	return changes
}

func (plan *compiledBundlePlan) addProjectConflict(reason string) {
	plan.report.Resources = append(plan.report.Resources, BundlePlanResource{Kind: "bundle", Status: BundleConflict, Reason: reason})
}

func checkBundleInstances(plan compiledBundlePlan, instances *instanceResources, base *yaml.Node) error {
	if instances == nil {
		return nil
	}
	if err := instances.checkEnvironmentIsolation(); err != nil {
		return err
	}
	if err := instances.checkExistingProjectResources(base); err != nil || plan.current == nil {
		return err
	}
	// Exclude verified members from checks against unrelated services.
	// The rendered instances already account for their aliases and variables.
	filtered := *plan.current
	filtered.Content = slices.Clone(plan.current.Content)
	verified := make(map[string]map[string]bool)
	for _, resource := range plan.resources {
		if resource.status == BundleUnchanged || resource.status == BundleUpdate {
			if verified[resource.kind] == nil {
				verified[resource.kind] = make(map[string]bool)
			}
			verified[resource.kind][resource.name] = true
		}
	}
	for index := 0; index < len(filtered.Content); index += 2 {
		kind := strings.TrimSuffix(filtered.Content[index].Value, "s")
		section := filtered.Content[index+1]
		if section.Kind != yaml.MappingNode || len(verified[kind]) == 0 {
			continue
		}
		remaining := *section
		remaining.Content = nil
		for i := 0; i < len(section.Content); i += 2 {
			if !verified[kind][section.Content[i].Value] {
				remaining.Content = append(remaining.Content, section.Content[i], section.Content[i+1])
			}
		}
		filtered.Content[index+1] = &remaining
	}
	return instances.checkExistingProjectResources(&filtered)
}

func (plan compiledBundlePlan) managedOwnership(journal *history.Journal) history.ManagedBundle {
	bundleID, instanceID := journal.ManagedIdentity(plan.source, plan.compose, plan.profile)
	resources := make(map[string]history.ManagedResource)
	for _, resource := range plan.previous.Resources {
		resources[resource.Path] = resource
	}
	var revisions, proofs []string
	for _, resource := range plan.resources {
		switch resource.status {
		case BundleCreate, BundleUnchanged, BundleUpdate:
		default:
			continue
		}
		path := journal.ManagedResourcePath(plan.compose, resource.kind, resource.name)
		fingerprint := journal.ManagedFingerprint(plan.compose, resource.kind, resource.name, resource.desired)
		integrity := journal.ManagedIntegrity(resource.integrity)
		if integrity == "" {
			integrity = journal.ManagedIntegrity(fingerprint)
		}
		revision := journal.ManagedRevision(resource.revision)
		resources[path] = history.ManagedResource{
			InstanceID: journal.ManagedInstance(instanceID, resource.binding), Kind: resource.kind,
			Path: path, Revision: revision, Integrity: integrity, Fingerprint: fingerprint,
		}
		if revision != "" {
			revisions = append(revisions, revision)
		}
		proofs = append(proofs, integrity, fingerprint)
	}
	ordered := slices.Collect(maps.Values(resources))
	slices.SortFunc(ordered, func(left, right history.ManagedResource) int {
		return cmp.Or(cmp.Compare(left.Kind, right.Kind), cmp.Compare(left.Path, right.Path))
	})
	return history.ManagedBundle{
		BundleID: bundleID, InstanceID: instanceID, Compose: plan.compose,
		Revision:  journal.ManagedRevision(strings.Join(revisions, "")),
		Integrity: journal.ManagedIntegrity(strings.Join(proofs, "")), Resources: ordered,
	}
}
