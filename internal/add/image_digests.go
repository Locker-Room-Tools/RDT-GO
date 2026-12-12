package add

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"
	"go.yaml.in/yaml/v3"

	"rdt/internal/history"
	"rdt/internal/projecterror"
)

var (
	imageDigestPattern   = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	imagePlatformPattern = regexp.MustCompile(`^linux/[a-z0-9][a-z0-9_]*(/[a-z0-9][a-z0-9._-]*)?$`)
)

// ImageDigest describes the current pin and any resolved proposal for a service.
type ImageDigest struct {
	Service          string `json:"service"`
	Registry         string `json:"registry,omitempty"`
	CurrentImage     string `json:"current_image,omitempty"`
	Platform         string `json:"platform,omitempty"`
	CurrentDigest    string `json:"current_digest,omitempty"`
	ProposedImage    string `json:"proposed_image,omitempty"`
	ResolvedDigest   string `json:"resolved_digest,omitempty"`
	DigestKind       string `json:"digest_kind,omitempty"`
	ResolvedPlatform string `json:"resolved_platform,omitempty"`
	Status           string `json:"status"`
	Reason           string `json:"reason,omitempty"`
}

// InspectImageDigests reads one Compose file. Only resolve enables public registry lookups.
func InspectImageDigests(ctx context.Context, path, service string, resolve bool) ([]ImageDigest, error) {
	return inspectImageDigests(ctx, path, service, resolve, publicImageTransport())
}

func inspectImageDigests(ctx context.Context, path, service string, resolve bool, transport http.RoundTripper) ([]ImageDigest, error) {
	project, err := openImageDigestProject(path)
	if err != nil {
		return nil, err
	}
	defer project.root.Close()
	if _, exists := project.services[service]; service != "" && !exists {
		return nil, &Failure{Kind: InputFailure, Err: errors.New("the selected service is absent from the Compose file")}
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	registry := newImageManifestRegistry(publicImageClient(transport))
	rows := make([]ImageDigest, 0, len(project.services))
	for _, name := range slices.Sorted(maps.Keys(project.services)) {
		if service != "" && service != name {
			continue
		}
		row, imageSource := project.inspect(name)
		if resolve && row.Status == "unresolved" {
			manifest, err := registry.manifest(ctx, imageSource.repository, imageSource.tag)
			if err != nil {
				row.Status, row.Reason = "lookup_failed", err.Error()
			} else {
				row.resolve(manifest)
				if row.ProposedImage != "" {
					if _, _, err := project.replace(imageSource, row.ProposedImage); err != nil {
						row.Status, row.Reason = "skipped", "cannot safely edit the image field in this YAML layout"
						row.ProposedImage = ""
					}
				}
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ApplyImageDigest publishes exactly the supplied digest, without contacting the registry.
func ApplyImageDigest(path, service, expectedImage, expectedPlatform, digest string) (ChangeResult, error) {
	_, expectedDigest, expectedPinned := strings.Cut(expectedImage, "@")
	if !composeServiceName.MatchString(service) || expectedImage == "" || !imageDigestPattern.MatchString(digest) ||
		(expectedPinned && !imageDigestPattern.MatchString(expectedDigest)) ||
		(expectedPlatform != "" && !imagePlatformPattern.MatchString(expectedPlatform)) {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: errors.New("apply requires a service, its reviewed image and applicable platform, and a sha256 digest")}
	}
	project, err := openImageDigestProject(path)
	if err != nil {
		return ChangeResult{}, err
	}
	defer project.root.Close()
	row, imageSource := project.inspect(service)
	if row.Status != "unresolved" {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: errors.New(row.Reason)}
	}
	currentTag, _, _ := strings.Cut(row.CurrentImage, "@")
	expectedTag, _, _ := strings.Cut(expectedImage, "@")
	proposed := currentTag + "@" + digest
	if row.Platform != expectedPlatform || currentTag != expectedTag ||
		(row.CurrentImage != expectedImage && row.CurrentImage != proposed) {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: errors.New("the Compose image or platform changed since review; inspect it again")}
	}
	if row.CurrentImage == proposed {
		return ChangeResult{Status: "unchanged", ProjectDir: filepath.ToSlash(filepath.Dir(path)), Files: []FileChange{}}, nil
	}
	merged, edits, err := project.replace(imageSource, proposed)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: errors.New("cannot safely edit the image field in this YAML layout")}
	}
	project.write.digestService = service
	return finishChange(project.composeProject, path, merged, edits, nil, Options{}, false, false, nil, history.ImageDigest)
}

// Check after journal recovery while the project lock still covers publication.
func checkDigestOwnership(journal *history.Journal, compose, service string) error {
	if service == "" {
		return errors.New("cannot identify the service for the digest update")
	}
	bundles, err := journal.ManagedBundles(compose)
	if err != nil {
		return fmt.Errorf("verify managed service ownership: %w", err)
	}
	path := journal.ManagedResourcePath(compose, "service", service)
	for _, bundle := range bundles {
		for _, resource := range bundle.Resources {
			if resource.Kind == "service" && resource.Path == path {
				return errors.New("a bundle manages this service. Pin the image in the bundle source, review with rdt bundle plan --diff and run rdt bundle apply --update")
			}
		}
	}
	return nil
}

type imageDigestProject struct {
	composeProject
	document, section *yaml.Node
	services          map[string]yaml.Node
}

func openImageDigestProject(path string) (_ imageDigestProject, err error) {
	project, err := (ComposeFiles{Output: path}).open()
	if err != nil {
		return imageDigestProject{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer func() {
		if err != nil {
			_ = project.root.Close()
		}
	}()
	if project.target.info == nil {
		return imageDigestProject{}, &Failure{Kind: ProjectFailure, Err: errors.New("expected an existing local Compose file")}
	}
	if err := checkArtifacts(project.root, project.target.name, nil); err != nil {
		return imageDigestProject{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	root, err := parseMapping(bytes.TrimPrefix(project.target.data, bom))
	if err != nil {
		return imageDigestProject{}, &Failure{Kind: projecterror.InvalidCompose, Err: errors.New("cannot read the Compose YAML mapping")}
	}
	services, _, err := serviceDefinitions(root)
	if err != nil {
		return imageDigestProject{}, &Failure{Kind: projecterror.InvalidCompose, Err: errors.New("cannot read the Compose service definitions")}
	}
	if root == nil {
		return imageDigestProject{composeProject: project}, nil
	}
	section, err := lookup(root, "services")
	if err != nil {
		return imageDigestProject{}, &Failure{Kind: projecterror.InvalidCompose, Err: errors.New("cannot read the Compose service definitions")}
	}
	return imageDigestProject{project, root, section, services}, nil
}

type digestImageSource struct {
	service, image  *yaml.Node
	repository, tag string
}

func (p imageDigestProject) inspect(name string) (row ImageDigest, source digestImageSource) {
	row.Service, row.Status = name, "skipped"
	if !composeServiceName.MatchString(name) || name == "-h" || name == "--help" {
		row.Reason = "unsupported service name"
		return row, source
	}
	_, service, err := locateService(p.document, name)
	if err != nil || service == nil {
		row.Reason = "no service defined in this Compose file"
		return row, source
	}
	if !slices.Contains(p.document.Content, p.section) || !slices.Contains(p.section.Content, service) {
		row.Reason = "service is inherited through a YAML merge or alias"
		return row, source
	}
	for _, mapping := range []*yaml.Node{p.document, p.section, service} {
		if mapping.Kind != yaml.MappingNode || mapping.Tag != "!!map" ||
			slices.ContainsFunc(mapping.Content, func(child *yaml.Node) bool { return child.Tag == "!!merge" }) ||
			(mapping.Anchor != "" && referencesAnchor(p.document, mapping)) {
			row.Reason = "service uses shared, inherited, or specially tagged YAML"
			return row, source
		}
	}
	include, _ := lookup(p.document, "include")
	if include != nil {
		row.Reason = "the Compose file uses includes"
		return row, source
	}
	for _, key := range []string{"build", "extends"} {
		if field, _ := lookup(service, key); field != nil {
			row.Reason = "the service uses " + key
			return row, source
		}
	}
	image, _ := lookup(service, "image")
	if image == nil {
		row.Reason = "no image defined in this Compose file"
		return row, source
	}
	if image.Kind != yaml.ScalarNode || image.Tag != "!!str" || image.Anchor != "" || strings.Contains(image.Value, "$") ||
		image.Style&^(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		row.Reason = "image must be an unshared, literal image reference"
		return row, source
	}
	named, err := reference.ParseNormalizedNamed(image.Value)
	if err != nil {
		row.Reason = "invalid image reference"
		return row, source
	}
	row.Registry = reference.Domain(named)
	if row.Registry != "docker.io" {
		row.Reason = "unsupported registry"
		return row, source
	}
	repository := reference.Path(named)
	if !publicImageRepository(repository) {
		row.Reason = "image is outside the public Docker Official Images allowlist"
		return row, source
	}
	if platform, _ := lookup(service, "platform"); platform != nil {
		if platform.Kind != yaml.ScalarNode || platform.Tag != "!!str" || !imagePlatformPattern.MatchString(platform.Value) {
			row.Reason = "platform must be a literal linux/architecture[/variant]"
			return row, source
		}
		row.Platform = platform.Value
	}
	if pinned, ok := named.(reference.Digested); ok {
		row.CurrentDigest = pinned.Digest().String()
		if !imageDigestPattern.MatchString(row.CurrentDigest) {
			row.Reason = "only sha256 pins are supported"
			row.CurrentDigest = ""
			return row, source
		}
	}
	row.CurrentImage = image.Value
	tagged, ok := named.(reference.Tagged)
	if !ok {
		row.Reason = "image has no explicit tag to resolve"
		if row.CurrentDigest != "" {
			row.Status, row.Reason = "pinned", "image is already pinned and has no tag to refresh"
		}
		return row, source
	}
	row.Status = "unresolved"
	return row, digestImageSource{service: service, image: image, repository: repository, tag: tagged.Tag()}
}

func (p imageDigestProject) replace(source digestImageSource, image string) ([]byte, []composeEdit, error) {
	value := yamlString(image)
	value.Style = source.image.Style
	return replaceServiceFields(p.target.data, p.document, p.section, source.service, yamlMapping("image", value))
}
