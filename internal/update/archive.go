package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxMember   = 96 << 20
	maxExpanded = 256 << 20
)

func extract(archive, name string, files []string) error {
	stem := strings.TrimSuffix(strings.TrimSuffix(name, ".zip"), ".tar.gz")
	executables := []string{"rdt", "rdt-mcp", "rdt-grpc"}
	if strings.HasSuffix(name, ".zip") {
		executables = []string{"rdt.exe", "rdt-mcp.exe", "rdt-grpc.exe"}
	}
	allowed := append(executables, "LICENSE", "RELEASE-NOTES.md", "THIRD-PARTY-NOTICES.txt", "rdt.proto")
	seen := make(map[string]bool)
	var total int64
	member := func(path string, directory, regular bool, size int64, src func() (io.ReadCloser, error)) error {
		if directory && (path == stem || path == stem+"/") && size == 0 {
			return nil
		}
		base, inPackage := strings.CutPrefix(path, stem+"/")
		if !inPackage || !regular || !slices.Contains(allowed, base) || seen[base] {
			return fmt.Errorf("unexpected or duplicate archive entry %q", path)
		}
		if size < 0 || size > maxMember || total+size > maxExpanded {
			return fmt.Errorf("archive entry %q exceeds the extraction limit", path)
		}
		seen[base] = true
		total += size
		if !slices.Contains(files, base) {
			return nil
		}
		if size == 0 {
			return fmt.Errorf("empty executable %q in RDT archive", base)
		}
		input, err := src()
		if err != nil {
			return err
		}
		defer input.Close()
		dst := filepath.Join(filepath.Dir(archive), base)
		output, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			return err
		}
		n, writeErr := io.Copy(output, io.LimitReader(input, size+1))
		if err := errors.Join(writeErr, output.Chmod(0755), output.Sync(), output.Close()); err != nil {
			return err
		}
		if n != size {
			return fmt.Errorf("executable %q has an unexpected size", base)
		}
		return nil
	}

	if strings.HasSuffix(name, ".zip") {
		reader, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer reader.Close()
		for _, file := range reader.File {
			if file.UncompressedSize64 > maxMember {
				return fmt.Errorf("archive entry %q exceeds the extraction limit", file.Name)
			}
			if err := member(file.Name, file.Mode().IsDir(), file.Mode().IsRegular(), int64(file.UncompressedSize64), file.Open); err != nil {
				return err
			}
		}
	} else if err := extractTar(archive, member); err != nil {
		return err
	}
	for _, file := range files {
		if !seen[file] {
			return fmt.Errorf("RDT archive is missing %q", file)
		}
	}
	return nil
}

func extractTar(path string, member func(string, bool, bool, int64, func() (io.ReadCloser, error)) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	expanded, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer expanded.Close()
	limited := &io.LimitedReader{R: expanded, N: maxExpanded + 1}
	archive := tar.NewReader(limited)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if err := member(header.Name, header.Typeflag == tar.TypeDir, header.Typeflag == tar.TypeReg, header.Size, func() (io.ReadCloser, error) {
			return io.NopCloser(archive), nil
		}); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, limited); err != nil {
		return err
	}
	if limited.N == 0 {
		return errors.New("RDT archive exceeds the extraction limit")
	}
	return nil
}
