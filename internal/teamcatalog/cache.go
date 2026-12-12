package teamcatalog

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const snapshotArchive = "catalog.zip"

func checkSnapshot(path string, pin Pin) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("catalog cache snapshot must be a directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return fmt.Errorf("open catalog cache snapshot: %w", err)
	}
	defer root.Close()
	archive, err := readSnapshotArchive(root, pin.SHA256)
	if err != nil {
		return err
	}
	members, err := readArchive(archive)
	if err != nil {
		return err
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read cached catalog: %v", err)
		}
		if name == "." || name == snapshotArchive {
			return nil
		}
		key := strings.ToLower(name)
		member, exists := members[key]
		if !exists || member.name != name || entry.IsDir() != member.directory {
			return fmt.Errorf("cached catalog contains an unexpected path %q", name)
		}
		delete(members, key)
		if member.directory {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("cached catalog file %q is not regular", name)
		}
		return verifyCachedFile(root, member)
	})
	if err != nil {
		return err
	}
	if len(members) != 0 {
		return errors.New("cached catalog is missing archived paths")
	}
	return verifyRevision(root.FS(), pin.Revision)
}

func readSnapshotArchive(root *os.Root, digest string) ([]byte, error) {
	info, err := root.Lstat(snapshotArchive)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("catalog cache snapshot has no regular verified ZIP")
	}
	if info.Size() > maxArchiveBytes {
		return nil, errors.New("cached catalog ZIP exceeds 16 MiB")
	}
	file, err := root.Open(snapshotArchive)
	if err != nil {
		return nil, errors.New("cannot open cached catalog ZIP")
	}
	defer file.Close()
	archive, err := io.ReadAll(io.LimitReader(file, maxArchiveBytes+1))
	if err != nil {
		return nil, errors.New("cannot read cached catalog ZIP")
	}
	if len(archive) > maxArchiveBytes || !matchesDigest(archive, digest) {
		return nil, errors.New("cached catalog ZIP SHA-256 mismatch")
	}
	return archive, nil
}

func verifyCachedFile(root *os.Root, member archiveMember) error {
	data, err := root.Open(filepath.FromSlash(member.name))
	if err != nil {
		return fmt.Errorf("cannot open cached catalog file %q", member.name)
	}
	defer data.Close()
	expected, err := member.file.Open()
	if err != nil {
		return fmt.Errorf("cannot open archived catalog file %q", member.name)
	}
	defer expected.Close()

	hash := sha256.New()
	size := int64(member.file.UncompressedSize64)
	info, err := data.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || info.Mode().Perm()&0o111 != 0 {
		return fmt.Errorf("cached catalog file %q changed", member.name)
	}
	n, err := io.Copy(hash, io.LimitReader(data, size+1))
	if err != nil || n != size {
		return fmt.Errorf("cannot read cached catalog file %q", member.name)
	}
	sum := hash.Sum(nil)
	hash.Reset()
	if _, err := io.Copy(hash, expected); err != nil || !bytes.Equal(sum, hash.Sum(nil)) {
		return fmt.Errorf("cached catalog file %q does not match the verified ZIP", member.name)
	}
	return nil
}
