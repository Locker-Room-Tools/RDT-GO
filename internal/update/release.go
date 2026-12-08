package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	repository   = "Locker-Room-Tools/RDT-GO"
	latestURL    = "https://api.github.com/repos/" + repository + "/releases/latest"
	downloadsURL = "https://github.com/" + repository + "/releases/download/"
	maxMetadata  = 1 << 20
	maxArchive   = 128 << 20
)

var stableTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func parseVersion(tag string) ([3]uint64, bool) {
	var version [3]uint64
	match := stableTag.FindStringSubmatch(tag)
	if match == nil {
		return version, false
	}
	for i, part := range match[1:] {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return version, false
		}
		version[i] = number
	}
	return version, true
}

func platforms(goos, goarch string) (extension string, names []string) {
	if goarch != "amd64" && goarch != "arm64" {
		return "", nil
	}
	switch goos {
	case "linux", "darwin":
		return ".tar.gz", []string{goos + "-" + goarch}
	case "windows":
		if goarch == "amd64" {
			return ".zip", []string{"windows-x86_64", "windows-amd64"}
		}
		return ".zip", []string{"windows-arm64"}
	}
	return "", nil
}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type release struct {
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

func (r release) asset(name string, limit int64) (asset, error) {
	var found asset
	for _, candidate := range r.Assets {
		if candidate.Name != name {
			continue
		}
		if found.Name != "" || candidate.URL != downloadsURL+r.Tag+"/"+name ||
			candidate.Size <= 0 || candidate.Size > limit {
			return asset{}, fmt.Errorf("invalid release asset %s", name)
		}
		if candidate.Digest != "" {
			digest, ok := strings.CutPrefix(candidate.Digest, "sha256:")
			if decoded, err := hex.DecodeString(digest); !ok || err != nil || len(decoded) != sha256.Size {
				return asset{}, fmt.Errorf("invalid GitHub digest for %s", name)
			}
		}
		found = candidate
	}
	return found, nil
}

func newClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Minute, CheckRedirect: checkRedirect}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 0 && len(via) < 5 && strings.HasPrefix(via[0].URL.String(), downloadsURL) &&
		req.URL.Scheme == "https" && req.URL.User == nil {
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return fmt.Errorf("unexpected GitHub release redirect to %q", req.URL.Host)
}

func get(ctx context.Context, client *http.Client, url string, dst io.Writer, limit int64) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if url == latestURL {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	req.Header.Set("User-Agent", "RDT-portable-updater")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return 0, fmt.Errorf("download exceeds %d bytes", limit)
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("download exceeds %d bytes", limit)
	}
	return n, err
}

func (a asset) download(ctx context.Context, client *http.Client, dst io.Writer) (string, error) {
	hash := sha256.New()
	n, err := get(ctx, client, a.URL, io.MultiWriter(hash, dst), a.Size)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", a.Name, err)
	}
	if n != a.Size {
		return "", fmt.Errorf("incomplete download of %s: got %d of %d bytes", a.Name, n, a.Size)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if a.Digest != "" && !strings.EqualFold(a.Digest, "sha256:"+digest) {
		return "", fmt.Errorf("GitHub SHA-256 mismatch for %s", a.Name)
	}
	return digest, nil
}

func checksum(manifest, name string) (string, error) {
	var digest string
	for line := range strings.SplitSeq(manifest, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./") != name {
			continue
		}
		decoded, err := hex.DecodeString(fields[0])
		if len(fields) != 2 || digest != "" || err != nil || len(decoded) != sha256.Size {
			return "", fmt.Errorf("invalid or duplicate SHA-256 entry for %s", name)
		}
		digest = strings.ToLower(fields[0])
	}
	if digest == "" {
		return "", fmt.Errorf("SHA256SUMS has no entry for %s", name)
	}
	return digest, nil
}

func latestRelease(ctx context.Context, client *http.Client) (release, [3]uint64, error) {
	var r release
	var body bytes.Buffer
	if _, err := get(ctx, client, latestURL, &body, maxMetadata); err != nil {
		return r, [3]uint64{}, fmt.Errorf("fetch the latest RDT release: %w", err)
	}
	if err := json.Unmarshal(body.Bytes(), &r); err != nil {
		return r, [3]uint64{}, fmt.Errorf("read RDT release metadata: %w", err)
	}
	version, ok := parseVersion(r.Tag)
	if !ok || r.Draft || r.Prerelease {
		return r, version, fmt.Errorf("GitHub returned an invalid stable RDT release tag %q", r.Tag)
	}
	return r, version, nil
}
