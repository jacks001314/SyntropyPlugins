// Package artifact creates and verifies deterministic Syntropy plugin archives.
package artifact

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jacks001314/SyntropyPlugins/tooling/syp/manifest"
)

const (
	ManifestName             = "syntropy.plugin.yaml"
	AgentInstructionsName    = "agent.md"
	MaxAgentInstructionsSize = 256 << 10
	MaxFiles                 = 4096
	MaxFileSize              = 64 << 20
	MaxTotalSize             = 256 << 20
)

var archiveTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

type Info struct {
	Digest   string
	Files    int
	Bytes    int64
	Manifest manifest.Manifest
	Icon     Icon
}

type sourceFile struct {
	name string
	path string
	mode fs.FileMode
	size int64
}

func PackDirectory(source, destination string) (Info, error) {
	files, total, err := collect(source)
	if err != nil {
		return Info{}, err
	}
	var buffer bytes.Buffer
	zw := zip.NewWriter(&buffer)
	for _, file := range files {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetModTime(archiveTime)
		if file.mode&0o111 != 0 || strings.HasPrefix(file.name, "bin/") {
			header.SetMode(0o755)
		} else {
			header.SetMode(0o644)
		}
		writer, createErr := zw.CreateHeader(header)
		if createErr != nil {
			_ = zw.Close()
			return Info{}, fmt.Errorf("create archive entry %q: %w", file.name, createErr)
		}
		input, openErr := os.Open(file.path)
		if openErr != nil {
			_ = zw.Close()
			return Info{}, fmt.Errorf("open %q: %w", file.name, openErr)
		}
		_, copyErr := io.Copy(writer, input)
		closeErr := input.Close()
		if copyErr != nil || closeErr != nil {
			_ = zw.Close()
			return Info{}, errors.Join(copyErr, closeErr)
		}
	}
	if err := zw.Close(); err != nil {
		return Info{}, fmt.Errorf("finish archive: %w", err)
	}
	if err := os.WriteFile(destination, buffer.Bytes(), 0o644); err != nil {
		return Info{}, fmt.Errorf("write archive: %w", err)
	}
	info, err := VerifyBytes(buffer.Bytes())
	if err != nil {
		return Info{}, fmt.Errorf("verify created archive: %w", err)
	}
	info.Bytes = total
	return info, nil
}

func VerifyFile(path string) (Info, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	return VerifyBytes(data)
}

// ExtractFile verifies an archive before materializing it into an empty
// staging directory. Publication is intentionally left to the caller.
func ExtractFile(path, destination string) (Info, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	info, err := VerifyBytes(data)
	if err != nil {
		return Info{}, err
	}
	entries, err := os.ReadDir(destination)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Info{}, fmt.Errorf("inspect extraction destination: %w", err)
	}
	if len(entries) != 0 {
		return Info{}, errors.New("extraction destination must be empty")
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return Info{}, fmt.Errorf("create extraction destination: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Info{}, err
	}
	root, err := filepath.Abs(destination)
	if err != nil {
		return Info{}, err
	}
	for _, file := range zr.File {
		name, err := validateArchiveName(file.Name)
		if err != nil {
			return Info{}, err
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		relative, err := filepath.Rel(root, target)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return Info{}, fmt.Errorf("archive path leaves destination: %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return Info{}, err
		}
		input, err := file.Open()
		if err != nil {
			return Info{}, err
		}
		mode := fs.FileMode(0o644)
		if file.Mode()&0o111 != 0 {
			mode = 0o755
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			_ = input.Close()
			return Info{}, err
		}
		_, copyErr := io.Copy(output, input)
		closeErr := errors.Join(output.Close(), input.Close())
		if copyErr != nil || closeErr != nil {
			return Info{}, errors.Join(copyErr, closeErr)
		}
	}
	return info, nil
}

func VerifyBytes(data []byte) (Info, error) {
	if len(data) > MaxTotalSize {
		return Info{}, errors.New("plugin archive exceeds size limit")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Info{}, fmt.Errorf("open plugin archive: %w", err)
	}
	if len(zr.File) == 0 || len(zr.File) > MaxFiles {
		return Info{}, errors.New("plugin archive file count is invalid")
	}
	seen := map[string]struct{}{}
	var parsed manifest.Manifest
	foundManifest := false
	foundAgentInstructions := false
	var expanded int64
	for _, file := range zr.File {
		name, err := validateArchiveName(file.Name)
		if err != nil {
			return Info{}, err
		}
		key := strings.ToLower(name)
		if _, exists := seen[key]; exists {
			return Info{}, fmt.Errorf("duplicate normalized archive path %q", name)
		}
		seen[key] = struct{}{}
		if file.FileInfo().Mode()&os.ModeSymlink != 0 || file.FileInfo().IsDir() {
			return Info{}, fmt.Errorf("unsupported archive entry %q", name)
		}
		if file.UncompressedSize64 > MaxFileSize {
			return Info{}, fmt.Errorf("archive entry %q exceeds size limit", name)
		}
		expanded += int64(file.UncompressedSize64)
		if expanded > MaxTotalSize {
			return Info{}, errors.New("expanded plugin archive exceeds size limit")
		}
		if name == ManifestName {
			r, openErr := file.Open()
			if openErr != nil {
				return Info{}, openErr
			}
			parsed, err = manifest.Parse(r)
			closeErr := r.Close()
			if err != nil || closeErr != nil {
				return Info{}, errors.Join(err, closeErr)
			}
			foundManifest = true
		}
		if name == AgentInstructionsName {
			if file.UncompressedSize64 == 0 || file.UncompressedSize64 > MaxAgentInstructionsSize {
				return Info{}, errors.New("plugin agent.md is empty or exceeds size limit")
			}
			r, openErr := file.Open()
			if openErr != nil {
				return Info{}, openErr
			}
			content, readErr := io.ReadAll(io.LimitReader(r, MaxAgentInstructionsSize+1))
			closeErr := r.Close()
			if readErr != nil || closeErr != nil {
				return Info{}, errors.Join(readErr, closeErr)
			}
			if len(content) > MaxAgentInstructionsSize || !utf8.Valid(content) || strings.TrimSpace(string(content)) == "" {
				return Info{}, errors.New("plugin agent.md must be non-empty UTF-8 text within the size limit")
			}
			foundAgentInstructions = true
		}
	}
	if !foundManifest {
		return Info{}, errors.New("plugin archive has no syntropy.plugin.yaml")
	}
	if !foundAgentInstructions {
		return Info{}, errors.New("plugin archive has no agent.md")
	}
	for platform, target := range parsed.Artifacts {
		if _, ok := seen[strings.ToLower(target.Entry)]; !ok {
			return Info{}, fmt.Errorf("artifact %q entry %q is missing", platform, target.Entry)
		}
	}
	for _, view := range parsed.Views {
		if _, ok := seen[strings.ToLower(view.Entry)]; !ok {
			return Info{}, fmt.Errorf("view %q entry %q is missing", view.ID, view.Entry)
		}
	}
	icon := Icon{}
	if parsed.Icon != "" {
		var iconFile *zip.File
		for _, file := range zr.File {
			if strings.EqualFold(file.Name, parsed.Icon) {
				iconFile = file
				break
			}
		}
		if iconFile == nil {
			return Info{}, fmt.Errorf("icon %q is missing", parsed.Icon)
		}
		reader, openErr := iconFile.Open()
		if openErr != nil {
			return Info{}, openErr
		}
		iconData, readErr := io.ReadAll(io.LimitReader(reader, MaxIconSize+1))
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			return Info{}, errors.Join(readErr, closeErr)
		}
		icon, err = readIcon(parsed.Icon, iconData)
		if err != nil {
			return Info{}, err
		}
	}
	digest := sha256.Sum256(data)
	return Info{Digest: "sha256:" + hex.EncodeToString(digest[:]), Files: len(zr.File), Bytes: expanded, Manifest: parsed, Icon: icon}, nil
}

func collect(root string) ([]sourceFile, int64, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, 0, err
	}
	var files []sourceFile
	var total int64
	seen := map[string]struct{}{}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not allowed: %s", path)
		}
		if entry.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular file is not allowed: %s", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if _, err := validateArchiveName(name); err != nil {
			return err
		}
		key := strings.ToLower(name)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("case-insensitive path collision: %s", name)
		}
		seen[key] = struct{}{}
		if info.Size() > MaxFileSize {
			return fmt.Errorf("file exceeds size limit: %s", name)
		}
		total += info.Size()
		if total > MaxTotalSize || len(files)+1 > MaxFiles {
			return errors.New("plugin package exceeds limits")
		}
		files = append(files, sourceFile{name: name, path: path, mode: info.Mode(), size: info.Size()})
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	if _, ok := seen[strings.ToLower(ManifestName)]; !ok {
		return nil, 0, errors.New("source has no syntropy.plugin.yaml")
	}
	if _, ok := seen[strings.ToLower(AgentInstructionsName)]; !ok {
		return nil, 0, errors.New("source has no agent.md")
	}
	return files, total, nil
}

func validateArchiveName(name string) (string, error) {
	if name == "" || strings.Contains(name, `\`) || strings.HasPrefix(name, "/") || strings.ContainsRune(name, '\x00') {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ":") {
			return "", fmt.Errorf("unsafe archive path %q", name)
		}
	}
	return name, nil
}
