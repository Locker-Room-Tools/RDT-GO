package teamcatalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	maxArchiveBytes = 16 << 20
	maxExtractBytes = 64 << 20
	maxArchiveFiles = 1024
	revisionFile    = "catalog.revision"
	presetDirectory = "presets"
)

var (
	revisionPattern = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	pathPattern     = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)*$`)
	devicePattern   = regexp.MustCompile(`^(AUX|CON|NUL|PRN|COM[1-9]|LPT[1-9])$`)
)

// Pin identifies an immutable ZIP archive at an explicitly trusted HTTPS source.
type Pin struct {
	URL      string `json:"url"`
	Revision string `json:"revision"`
	SHA256   string `json:"sha256"`
}

func (p Pin) archiveURL() (string, error) {
	if !revisionPattern.MatchString(p.Revision) {
		return "", errors.New("catalog revision must be a full lowercase Git commit ID")
	}
	if !digestPattern.MatchString(p.SHA256) {
		return "", errors.New("catalog SHA-256 must contain 64 lowercase hexadecimal digits")
	}
	source, err := url.Parse(p.URL)
	if err != nil || source.Scheme != "https" || source.Hostname() == "" || source.User != nil ||
		source.RawPath != "" || source.RawQuery != "" || source.ForceQuery || strings.Contains(p.URL, "#") {
		return "", errors.New("catalog source must be a credential-free HTTPS base URL without query or fragment")
	}
	basePath := strings.TrimSuffix(source.Path, "/")
	if basePath != "" && (!pathPattern.MatchString(strings.TrimPrefix(basePath, "/")) || path.Clean(basePath) != basePath) {
		return "", errors.New("catalog source has an invalid base path")
	}
	source.Path = basePath + "/" + p.Revision + ".zip"
	return source.String(), nil
}

func downloadArchive(ctx context.Context, client *http.Client, pin Pin) ([]byte, error) {
	address, err := pin.archiveURL()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("cannot construct catalog download request")
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "RDT-catalog")
	downloadClient := *client
	downloadClient.Jar = nil
	downloadClient.Timeout = 30 * time.Second
	downloadClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	response, err := downloadClient.Do(req)
	if err != nil {
		return nil, errors.New("catalog HTTPS request failed")
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return nil, errors.New("catalog source redirected the download")
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog source returned HTTP %d", response.StatusCode)
	}
	encoding := response.Header.Get("Content-Encoding")
	if response.Uncompressed || (encoding != "" && encoding != "identity") {
		return nil, errors.New("catalog source returned an unsupported content encoding")
	}
	if response.ContentLength > maxArchiveBytes {
		return nil, errors.New("catalog ZIP exceeds 16 MiB")
	}
	archive, err := io.ReadAll(io.LimitReader(response.Body, maxArchiveBytes+1))
	if err != nil {
		return nil, errors.New("cannot read catalog download")
	}
	if len(archive) > maxArchiveBytes {
		return nil, errors.New("catalog ZIP exceeds 16 MiB")
	}
	if !matchesDigest(archive, pin.SHA256) {
		return nil, errors.New("catalog SHA-256 mismatch")
	}
	return archive, nil
}

func matchesDigest(archive []byte, digest string) bool {
	sum := sha256.Sum256(archive)
	return hex.EncodeToString(sum[:]) == digest
}

func readArchive(data []byte) (map[string]archiveMember, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("cannot open catalog ZIP")
	}
	if len(reader.File) > maxArchiveFiles {
		return nil, errors.New("catalog ZIP has more than 1024 entries")
	}
	var expanded uint64
	paths := make(map[string]archiveMember)
	for _, file := range reader.File {
		name, directory, err := archivePath(file)
		if err != nil {
			return nil, err
		}
		if err := recordArchiveMember(paths, name, directory, file); err != nil {
			return nil, err
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if err := recordArchiveMember(paths, dir, true, nil); err != nil {
				return nil, err
			}
		}
		if file.UncompressedSize64 > maxExtractBytes-expanded {
			return nil, errors.New("expanded catalog ZIP exceeds 64 MiB")
		}
		expanded += file.UncompressedSize64
	}
	return paths, nil
}

func extractArchive(stage string, archive []byte, revision string) error {
	members, err := readArchive(archive)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		return fmt.Errorf("open catalog staging directory: %w", err)
	}
	defer root.Close()
	for _, member := range members {
		parent := path.Dir(member.name)
		if member.directory {
			parent = member.name
		}
		if err := root.MkdirAll(filepath.FromSlash(parent), 0o700); err != nil {
			return fmt.Errorf("create catalog staging subdirectory: %w", err)
		}
		if !member.directory {
			if err := copyArchiveFile(root, member.name, member.file); err != nil {
				return err
			}
		}
	}
	return verifyRevision(root.FS(), revision)
}

type archiveMember struct {
	name      string
	directory bool
	file      *zip.File
}

func recordArchiveMember(paths map[string]archiveMember, name string, directory bool, file *zip.File) error {
	key := strings.ToLower(name)
	if previous, ok := paths[key]; ok {
		if previous.name != name || previous.directory != directory || previous.file != nil && file != nil {
			return errors.New("catalog ZIP contains duplicate or conflicting paths")
		}
		if file == nil {
			return nil
		}
	}
	paths[key] = archiveMember{name: name, directory: directory, file: file}
	return nil
}

func archivePath(file *zip.File) (string, bool, error) {
	mode := file.Mode()
	directory := mode.Type() == fs.ModeDir
	name := file.Name
	if directory {
		name = strings.TrimSuffix(name, "/")
	}
	if len(name) > 240 || strings.Count(name, "/") > 12 || !pathPattern.MatchString(name) || path.Clean(name) != name || name == "." || name == ".." {
		return "", false, errors.New("catalog ZIP contains an unsafe path")
	}
	for part := range strings.SplitSeq(name, "/") {
		base, _, _ := strings.Cut(part, ".")
		if strings.HasSuffix(part, ".") || devicePattern.MatchString(strings.ToUpper(base)) {
			return "", false, errors.New("catalog ZIP contains an unsafe path")
		}
	}
	if name != revisionFile && name != presetDirectory && !strings.HasPrefix(name, presetDirectory+"/") {
		return "", false, errors.New("catalog ZIP paths must be within presets/ or the catalog.revision marker")
	}
	if (name == revisionFile && directory) || (name == presetDirectory && !directory) ||
		(directory && (!strings.HasSuffix(file.Name, "/") || file.UncompressedSize64 != 0)) ||
		(!directory && (!mode.IsRegular() || mode.Perm()&0o111 != 0)) || file.Flags&1 != 0 {
		return "", false, errors.New("catalog ZIP permits only directories and unencrypted non-executable regular files")
	}
	if name == revisionFile && file.UncompressedSize64 > 65 {
		return "", false, errors.New("catalog ZIP has an invalid revision marker")
	}
	return name, directory, nil
}

func copyArchiveFile(root *os.Root, name string, file *zip.File) error {
	source, err := file.Open()
	if err != nil {
		return errors.New("cannot open file in catalog ZIP")
	}
	defer source.Close()
	target, err := root.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create catalog staging file: %w", err)
	}
	_, copyErr := io.Copy(target, source)
	closeErr := target.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return fmt.Errorf("extract catalog ZIP file: %w", err)
	}
	return nil
}

func verifyRevision(source fs.FS, revision string) error {
	marker, err := source.Open(revisionFile)
	if err != nil {
		return errors.New("catalog ZIP has no readable revision marker")
	}
	defer marker.Close()
	data, err := io.ReadAll(io.LimitReader(marker, 66))
	if err != nil || string(data) != revision+"\n" {
		return errors.New("catalog revision marker does not match the pinned revision")
	}
	return nil
}
