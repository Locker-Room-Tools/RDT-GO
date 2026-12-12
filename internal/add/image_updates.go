package add

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/distribution/reference"
	"go.yaml.in/yaml/v3"

	"rdt/internal/projecterror"
)

const (
	imageTagRequests = 18
	imageTagPages    = 3
	imageTagBodySize = 2 << 20
)

var (
	// Only known public repositories can leave the machine, even for shorthand references.
	officialImageNames = strings.Fields(`
		alpine busybox caddy cassandra debian golang httpd influxdb mariadb memcached
		mongo mongo-express mysql nats nginx node php phpmyadmin postgres python rabbitmq
		redis traefik ubuntu zookeeper
	`)
	stableImageTag  = regexp.MustCompile(`^(v?)(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8}))?$`)
	errHubRateLimit = errors.New("check reached the Docker Hub rate limit")
)

// ImageUpdate describes the tag check for one Compose service.
type ImageUpdate struct {
	Service     string `json:"service"`
	Registry    string `json:"registry,omitempty"`
	Image       string `json:"image,omitempty"`
	CurrentTag  string `json:"current_tag,omitempty"`
	ProposedTag string `json:"proposed_tag,omitempty"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

// CheckImageUpdates checks literal tags in one local Compose file using public metadata.
func CheckImageUpdates(ctx context.Context, path string) ([]ImageUpdate, error) {
	return checkImageUpdates(ctx, path, publicImageTransport())
}

func publicImageTransport() *http.Transport {
	return &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
}

func publicImageClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		Timeout:   4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func checkImageUpdates(ctx context.Context, path string, transport http.RoundTripper) ([]ImageUpdate, error) {
	services, err := imageUpdateServices(path)
	if err != nil {
		return nil, &Failure{Kind: projecterror.InvalidCompose, Err: err}
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := publicImageClient(transport)
	requests := imageTagRequests
	rateLimited := false
	listings := make(map[string]imageTagListing)
	results := make([]ImageUpdate, 0, len(services))
	for _, name := range slices.Sorted(maps.Keys(services)) {
		service := services[name]
		result := inspectServiceImage(name, &service)
		if result.Status != "skipped" {
			listing, cached := listings[result.Image]
			if !cached {
				if rateLimited {
					listing.err = errHubRateLimit
				} else {
					listing = fetchImageTags(ctx, client, result.Image, &requests)
					rateLimited = errors.Is(listing.err, errHubRateLimit)
				}
				listings[result.Image] = listing
			}
			result.applyImageTags(listing)
		}
		results = append(results, result)
	}
	return results, nil
}

func imageUpdateServices(path string) (map[string]yaml.Node, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, errors.New("expected a readable local Compose file")
	}
	defer root.Close()
	snapshot, err := readCompose(root, filepath.Base(path))
	if err != nil || snapshot.info == nil {
		return nil, errors.New("expected a readable local Compose file")
	}
	mapping, err := parseMapping(bytes.TrimPrefix(snapshot.data, bom))
	if err != nil {
		return nil, errors.New("cannot read the Compose YAML mapping")
	}
	services, _, err := serviceDefinitions(mapping)
	if err != nil {
		return nil, errors.New("cannot read the Compose service definitions")
	}
	return services, nil
}

func inspectServiceImage(name string, service *yaml.Node) (result ImageUpdate) {
	result.Service, result.Status = name, "skipped"
	if !composeServiceName.MatchString(name) || name == "-h" || name == "--help" {
		result.Reason = "unsupported service name"
		return result
	}
	image, err := lookup(service, "image")
	if err != nil || image == nil {
		result.Reason = "no image defined in this Compose file"
		return result
	}
	image = dereference(image)
	if image.Kind != yaml.ScalarNode || image.Tag != "!!str" || strings.Contains(image.Value, "$") {
		result.Reason = "image must be a literal reference"
		return result
	}

	named, err := reference.ParseNormalizedNamed(image.Value)
	if err != nil {
		result.Reason = "invalid image reference"
		return result
	}
	result.Registry, result.Image = reference.Domain(named), reference.Path(named)
	if tagged, ok := named.(reference.Tagged); ok {
		result.CurrentTag = tagged.Tag()
	}
	if _, pinned := named.(reference.Digested); pinned {
		result.Reason = "image is pinned by digest"
		return result
	}
	if result.Registry != "docker.io" {
		result.Reason = "unsupported registry"
		return result
	}
	if !publicImageRepository(result.Image) {
		result.Reason = "image is outside the public Docker Official Images allowlist"
		return result
	}
	if !stableImageTag.MatchString(result.CurrentTag) {
		result.Reason = "ambiguous tag (expected a stable numeric major.minor or major.minor.patch tag)"
		return result
	}
	result.Status = "no_update_found"
	return result
}

func publicImageRepository(image string) bool {
	repository, officialNamespace := strings.CutPrefix(image, "library/")
	return officialNamespace && slices.Contains(officialImageNames, repository)
}

type imageTagListing struct {
	tags      []string
	truncated bool
	err       error
}

func fetchImageTags(ctx context.Context, client *http.Client, image string, remaining *int) imageTagListing {
	if *remaining == 0 {
		return imageTagListing{err: errors.New("the Docker Hub request limit was reached")}
	}
	var listing imageTagListing
	for page := 1; page <= imageTagPages && *remaining > 0; page++ {
		if ctx.Err() != nil {
			return imageTagListing{err: errors.New("the Docker Hub check timed out")}
		}
		url := "https://hub.docker.com/v2/namespaces/library/repositories/" +
			strings.TrimPrefix(image, "library/") + "/tags?page_size=100&page=" + strconv.Itoa(page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return imageTagListing{err: errors.New("could not create the Docker Hub request")}
		}
		req.Header.Set("Accept", "application/json")
		(*remaining)--
		resp, err := client.Do(req)
		if err != nil {
			return imageTagListing{err: errors.New("request to Docker Hub failed or timed out")}
		}
		tags, next, err := readImageTagPage(resp)
		if err != nil {
			return imageTagListing{err: err}
		}
		listing.tags = append(listing.tags, tags...)
		if !next {
			return listing
		}
	}
	listing.truncated = true
	return listing
}

func readImageTagPage(resp *http.Response) ([]string, bool, error) {
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return nil, false, errHubRateLimit
	default:
		return nil, false, fmt.Errorf("tag request to Docker Hub returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, imageTagBodySize+1))
	if err != nil || len(data) > imageTagBodySize {
		return nil, false, errors.New("could not read the Docker Hub tag response within the size limit")
	}
	var page struct {
		Next    string `json:"next"`
		Results []struct {
			Name string `json:"name"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &page); err != nil || page.Results == nil {
		return nil, false, errors.New("invalid Docker Hub tag response")
	}
	tags := make([]string, 0, len(page.Results))
	for _, result := range page.Results {
		tags = append(tags, result.Name)
	}
	return tags, page.Next != "", nil
}

func (result *ImageUpdate) applyImageTags(listing imageTagListing) {
	if listing.err != nil {
		result.Status, result.Reason = "lookup_failed", listing.err.Error()
		return
	}
	current := stableImageTag.FindStringSubmatch(result.CurrentTag)
	bestMinor, bestPatch := versionPart(current[3]), versionPart(current[5])
	for _, tag := range listing.tags {
		candidate := stableImageTag.FindStringSubmatch(tag)
		if candidate == nil || candidate[1] != current[1] || candidate[2] != current[2] ||
			(candidate[5] == "") != (current[5] == "") {
			continue
		}
		minor, patch := versionPart(candidate[3]), versionPart(candidate[5])
		if minor > bestMinor || (minor == bestMinor && patch > bestPatch) {
			bestMinor, bestPatch = minor, patch
			result.Status, result.ProposedTag = "update_available", tag
		}
	}
	if listing.truncated {
		result.Reason = "only the bounded pages of Docker Hub tags were checked"
	}
}

func versionPart(part string) int {
	value, _ := strconv.Atoi(part)
	return value
}
