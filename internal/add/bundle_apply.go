package add

import (
	"bytes"
	"errors"
	"os"
	"reflect"

	"rdt/internal/history"
)

// BundleApplyOptions controls whether a verified managed update may proceed.
type BundleApplyOptions struct {
	Update bool
}

// ApplyBundle adds new resources and, with explicit opt-in, updates managed
// resources whose live definitions still match their recorded baseline.
func ApplyBundle(input ManagedBundleInput, options BundleApplyOptions) (BundlePlan, error) {
	project, err := input.Paths.open()
	if err != nil {
		return BundlePlan{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()

	preview, hadPending, err := readManagedBundlePlan(project, input)
	if err != nil {
		return preview.report, err
	}
	write, preflightErr := bundleWriteRequired(preview.report, options)
	if !hadPending && (preflightErr != nil || !write) {
		return preview.report, preflightErr
	}

	_, err = withProjectWriteLock(project.root, func() (bool, error) {
		if err := verifyManagedCompose(project); err != nil {
			return false, err
		}
		if hadPending {
			if err := recoverManagedHistory(project.root); err != nil {
				return false, err
			}
		}
		locked, pending, err := readManagedBundlePlan(project, input)
		if err != nil {
			return false, err
		}
		if pending {
			return false, errors.New("a managed bundle write is still pending")
		}
		if preview.source != locked.source {
			return false, errors.New("the bundle source changed while preparing apply; review the plan again")
		}
		if !reflect.DeepEqual(preview.report, locked.report) ||
			!reflect.DeepEqual(preview.resources, locked.resources) ||
			!reflect.DeepEqual(preview.changes, locked.changes) ||
			!reflect.DeepEqual(preview.previous, locked.previous) || preview.secret != locked.secret {
			if hadPending && !locked.report.HasDrift() {
				preview = locked
				return false, nil
			}
			return false, errors.New("the bundle or project changed while preparing apply; review the plan again")
		}
		if preflightErr != nil || !write {
			return false, preflightErr
		}
		changes := locked.changes
		var baseline *history.ManagedBundle
		if locked.previous.InstanceID != "" {
			baseline = &locked.previous
		}
		managed := managedWrite{
			baseline:  baseline,
			ownership: locked.managedOwnership,
			verify: func() error {
				if err := verifyManagedCompose(project); err != nil {
					return err
				}
				return verifyManagedFiles(project.root, locked.resources)
			},
		}
		entry := historyEntry(history.BundleApply, project.target, 1+len(changes.files), nil)
		return applyLocked(project.root, project.target, project.base, changes.compose, changes.files, locked.secret, entry, writeOptions{managed: &managed})
	})
	if err != nil {
		return preview.report, &Failure{Kind: ApplyFailure, Err: err}
	}
	return preview.report, nil
}

type managedWrite struct {
	baseline  *history.ManagedBundle
	ownership func(*history.Journal) history.ManagedBundle
	verify    func() error
}

func readManagedBundlePlan(project composeProject, input ManagedBundleInput) (compiledBundlePlan, bool, error) {
	journal, err := history.Open(project.root, false)
	if err != nil {
		return compiledBundlePlan{}, false, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer journal.Close()
	plan, err := project.planBundle(input, journal)
	if err != nil {
		return plan, false, err
	}
	entries, err := journal.Entries()
	if err != nil {
		return plan, false, &Failure{Kind: ProjectFailure, Err: err}
	}
	for _, entry := range entries {
		if entry.Operation == history.BundleApply && entry.Status == history.Pending {
			return plan, true, nil
		}
	}
	return plan, false, nil
}

func recoverManagedHistory(root *os.Root) error {
	journal, err := history.Open(root, false)
	if err != nil {
		return err
	}
	defer journal.Close()
	locked, err := journal.Lock(false)
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("the project history changed while preparing apply")
	}
	return recoverHistory(root, journal)
}

func bundleWriteRequired(plan BundlePlan, options BundleApplyOptions) (bool, error) {
	create, update := false, false
	for _, resource := range plan.Resources {
		switch resource.Status {
		case BundleCreate:
			create = true
		case BundleUpdate:
			update = true
		case BundleUnchanged:
		case BundleRemoved:
			return false, &Failure{Kind: ProjectFailure, Err: errors.New("the bundle has removed definitions; review them before applying")}
		default:
			return false, &Failure{Kind: ProjectFailure, Err: errors.New("the plan has conflicts or local edits; resolve them before applying")}
		}
	}
	if update && !options.Update {
		return false, &Failure{Kind: InputFailure, Err: errors.New("the plan includes managed updates; pass --update to apply them")}
	}
	return create || update, nil
}

func verifyManagedCompose(project composeProject) error {
	if project.base != nil {
		if err := checkUnchanged(project.root, *project.base); err != nil {
			return err
		}
	}
	if project.target.info != nil {
		return checkUnchanged(project.root, project.target)
	}
	current, err := readCompose(project.root, project.target.name)
	if err != nil {
		return err
	}
	if current.info != nil {
		return errors.New("the Compose file appeared while preparing the bundle")
	}
	return nil
}

func verifyManagedFiles(root *os.Root, resources []compiledBundleResource) error {
	for _, resource := range resources {
		if resource.kind != "file" || resource.status != BundleUnchanged {
			continue
		}
		current, exists, err := readManagedArtifact(root, resource.name)
		if err != nil || !exists || !bytes.Equal(current, resource.current) {
			return errors.New("a managed companion file changed while preparing apply")
		}
	}
	return nil
}
