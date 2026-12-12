package add

// ManagedBundleInput describes a bundle source and its Compose project.
// Load must read and resolve the selected profile on every call.
type ManagedBundleInput struct {
	Paths     ComposeFiles
	Path      string
	Profile   string
	PresetDir string
	Load      func() ([]PresetRequest, error)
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
