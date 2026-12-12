package add

import (
	"bytes"
	"errors"
	"os"
	"strings"
)

const (
	BundleMissing BundlePlanStatus = "missing"
	BundleChanged BundlePlanStatus = "changed"
)

// VerifyBundle compares declared outputs in a portable checkout. Matching
// content never grants ownership or authorizes a managed write.
func VerifyBundle(input BundleInput) (BundlePlan, error) {
	project, err := input.Paths.open()
	if err != nil {
		return BundlePlan{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()
	plan, instances, err := project.renderBundleInput(input)
	if err != nil {
		return BundlePlan{}, err
	}
	if err := checkArtifacts(nil, "", plan.files); err != nil {
		return BundlePlan{}, errors.New("bundle declares conflicting output paths")
	}
	for i := range plan.resources {
		resource := &plan.resources[i]
		resource.status, resource.reason = resource.compareOutput(project.root, &plan)
		plan.report.Resources = append(plan.report.Resources, resource.reportRow())
	}
	if plan.report.HasDrift() {
		return plan.report, nil
	}

	// Check cross-service constraints even when each individual resource matches.
	services, err := lookup(plan.desired, "services")
	switch {
	case checkBundleInstances(plan, instances, nil) != nil:
		plan.addProjectConflict("named instances conflict with the selected Compose project")
	case project.checkBundleReferences(project.target.data) != nil:
		plan.addProjectConflict("cannot verify Compose references")
	case err != nil || services == nil || project.checkBatchPorts(project.target.data, services) != nil:
		plan.addProjectConflict("cannot verify published ports for the bundle")
	}
	return plan.report, nil
}

func (resource compiledBundleResource) compareOutput(root *os.Root, plan *compiledBundlePlan) (BundlePlanStatus, string) {
	var current []byte
	var exists bool
	var err error
	if resource.kind == "file" {
		name, safe := companionName(resource.name)
		if !safe || strings.EqualFold(name, plan.compose) {
			return BundleConflict, "unsafe generated file path"
		}
		current, exists, err = readBundleArtifact(root, resource.name)
	} else {
		node, lookupErr := bundleComposeResource(plan.current, resource.kind, resource.name)
		err = lookupErr
		exists = node != nil
		if err == nil && exists {
			current, err = canonicalBundleValue(node)
		}
	}
	switch {
	case err != nil:
		return BundleConflict, "cannot safely inspect the declared output"
	case !exists:
		return BundleMissing, "declared output is absent"
	case !bytes.Equal(current, resource.desired):
		return BundleChanged, "content differs from the rendered bundle"
	default:
		return BundleUnchanged, "matches the rendered bundle"
	}
}
