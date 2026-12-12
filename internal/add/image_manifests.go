package add

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	imageManifestRequests = 18
	imageTokenBodyLimit   = 16 << 10
	ociImageIndex         = "application/vnd.oci.image.index.v1+json"
	ociImageManifest      = "application/vnd.oci.image.manifest.v1+json"
	dockerManifestList    = "application/vnd.docker.distribution.manifest.list.v2+json"
	dockerImageManifest   = "application/vnd.docker.distribution.manifest.v2+json"
)

var bearerTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

type registryManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	ArtifactType  string            `json:"artifactType"`
	Config        imageDescriptor   `json:"config"`
	Layers        []imageDescriptor `json:"layers"`
	Manifests     []imageDescriptor `json:"manifests"`
	digest        string
}

type imageDescriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Platform  struct {
		OS           string   `json:"os"`
		Architecture string   `json:"architecture"`
		Variant      string   `json:"variant"`
		OSVersion    string   `json:"os.version"`
		OSFeatures   []string `json:"os.features"`
		Features     []string `json:"features"`
	} `json:"platform"`
}

func (row *ImageDigest) resolve(manifest registryManifest) {
	digest, kind, platform, err := manifest.selectDigest(row.Platform)
	if err != nil {
		row.Status, row.Reason = "skipped", err.Error()
		return
	}
	row.ResolvedDigest, row.DigestKind, row.ResolvedPlatform = digest, kind, platform
	if digest == row.CurrentDigest {
		row.Status = "up_to_date"
		return
	}
	row.Status = "pin_available"
	if row.CurrentDigest != "" {
		row.Status = "refresh_available"
	}
	tagged, _, _ := strings.Cut(row.CurrentImage, "@")
	row.ProposedImage = tagged + "@" + digest
}

func (m registryManifest) selectDigest(requested string) (digest, kind, platform string, err error) {
	if m.MediaType == ociImageManifest || m.MediaType == dockerImageManifest {
		if requested != "" {
			return "", "", "", errors.New("a standalone manifest does not declare its platform in registry manifest metadata")
		}
		return m.digest, "image_manifest", "", nil
	}
	if requested == "" {
		return m.digest, "image_index", "", nil
	}
	for _, entry := range m.Manifests {
		p := entry.Platform
		base := p.OS + "/" + p.Architecture
		full := base
		if p.Variant != "" {
			full += "/" + p.Variant
		}
		if (entry.MediaType == ociImageIndex || entry.MediaType == dockerManifestList) && base == "/" {
			return "", "", "", errors.New("an unlabelled nested index prevents an unambiguous platform match")
		}
		if requested != base && requested != full {
			continue
		}
		if digest != "" {
			return "", "", "", errors.New("multiple manifests match the Compose platform; specify an unambiguous variant")
		}
		if !imagePlatformPattern.MatchString(full) || p.OSVersion != "" || len(p.OSFeatures) != 0 || len(p.Features) != 0 ||
			(entry.MediaType != ociImageManifest && entry.MediaType != dockerImageManifest) || !imageDigestPattern.MatchString(entry.Digest) {
			return "", "", "", errors.New("the matching platform descriptor is unsupported")
		}
		digest, platform = entry.Digest, full
	}
	if digest == "" {
		return "", "", "", errors.New("no manifest matches the Compose platform and variant")
	}
	return digest, "platform_manifest", platform, nil
}

type imageManifestResult struct {
	manifest registryManifest
	err      error
}

type imageManifestRegistry struct {
	client    *http.Client
	remaining int
	tokens    map[string]string
	manifests map[string]imageManifestResult
	limited   bool
}

func newImageManifestRegistry(client *http.Client) *imageManifestRegistry {
	return &imageManifestRegistry{
		client:    client,
		remaining: imageManifestRequests,
		tokens:    make(map[string]string),
		manifests: make(map[string]imageManifestResult),
	}
}

func (r *imageManifestRegistry) manifest(ctx context.Context, repository, tag string) (registryManifest, error) {
	key := repository + ":" + tag
	if cached, ok := r.manifests[key]; ok {
		return cached.manifest, cached.err
	}
	manifest, err := r.fetchManifest(ctx, repository, tag)
	r.manifests[key] = imageManifestResult{manifest, err}
	return manifest, err
}

func (r *imageManifestRegistry) fetchManifest(ctx context.Context, repository, tag string) (registryManifest, error) {
	token := r.tokens[repository]
	if token == "" {
		query := url.Values{"service": {"registry.docker.io"}, "scope": {"repository:" + repository + ":pull"}}
		body, _, err := r.get(ctx, "https://auth.docker.io/token?"+query.Encode(), "application/json", "", imageTokenBodyLimit)
		if err != nil {
			return registryManifest{}, err
		}
		var response struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(body, &response); err != nil || !bearerTokenPattern.MatchString(response.Token) {
			return registryManifest{}, errors.New("invalid Docker Hub token response")
		}
		token = response.Token
		r.tokens[repository] = token
	}
	accept := strings.Join([]string{ociImageIndex, dockerManifestList, ociImageManifest, dockerImageManifest}, ", ")
	body, headers, err := r.get(ctx, "https://registry-1.docker.io/v2/"+repository+"/manifests/"+url.PathEscape(tag), accept, token, imageTagBodySize)
	if err != nil {
		return registryManifest{}, err
	}
	contentType, _, err := mime.ParseMediaType(headers.Get("Content-Type"))
	if err != nil {
		return registryManifest{}, errors.New("invalid Docker Hub manifest media type")
	}
	var manifest registryManifest
	if err := json.Unmarshal(body, &manifest); err != nil || manifest.SchemaVersion != 2 || manifest.ArtifactType != "" ||
		(manifest.MediaType != "" && manifest.MediaType != contentType) {
		return registryManifest{}, errors.New("invalid Docker Hub image manifest")
	}
	switch contentType {
	case ociImageIndex, dockerManifestList:
		if len(manifest.Manifests) == 0 {
			return registryManifest{}, errors.New("the Docker Hub image index has no manifests")
		}
	case ociImageManifest, dockerImageManifest:
		if !imageDigestPattern.MatchString(manifest.Config.Digest) || manifest.Layers == nil ||
			(manifest.Config.MediaType != "application/vnd.oci.image.config.v1+json" &&
				manifest.Config.MediaType != "application/vnd.docker.container.image.v1+json") {
			return registryManifest{}, errors.New("the Docker Hub manifest is missing image configuration or layers")
		}
	default:
		return registryManifest{}, errors.New("unsupported Docker Hub manifest media type")
	}
	manifest.MediaType = contentType
	manifest.digest = fmt.Sprintf("sha256:%x", sha256.Sum256(body))
	if headers.Get("Docker-Content-Digest") != manifest.digest {
		return registryManifest{}, errors.New("the Docker Hub manifest digest is missing or does not match the response")
	}
	return manifest, nil
}

func (r *imageManifestRegistry) get(ctx context.Context, path, accept, token string, limit int64) ([]byte, http.Header, error) {
	if r.limited {
		return nil, nil, errHubRateLimit
	}
	if r.remaining == 0 {
		return nil, nil, errors.New("the Docker Hub request limit was reached")
	}
	if ctx.Err() != nil {
		return nil, nil, errors.New("the Docker Hub digest check was canceled or timed out")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, errors.New("could not create the Docker Hub request")
	}
	req.Header.Set("Accept", accept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.remaining--
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, nil, errors.New("request to Docker Hub failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		r.limited = true
		return nil, nil, errHubRateLimit
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("digest request to Docker Hub returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, nil, errors.New("could not read the Docker Hub response within the size limit")
	}
	return body, resp.Header, nil
}
