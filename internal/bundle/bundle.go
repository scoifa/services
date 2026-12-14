package bundle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"

	"github.com/scoifa/services/internal/site"
)

const manifestName = "manifest.json"

var revisionName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func ValidRevision(name string) bool { return revisionName.MatchString(name) }

type Manifest struct {
	Revision string            `json:"revision"`
	Files    map[string]string `json:"files"`
}

func Seal(root, revision string, files map[string]string) (string, error) {
	data, err := encode(Manifest{Revision: revision, Files: files})
	if err != nil {
		return "", err
	}
	empty, err := extraDirectories(filepath.Join(root, "site"), files)
	if err != nil {
		return "", err
	}
	// WalkDir visits parents first. Remove each empty tree from the leaves up.
	for i := len(empty) - 1; i >= 0; i-- {
		if err := os.Remove(empty[i]); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(root, manifestName), data, 0o600); err != nil {
		return "", err
	}
	return site.Digest(data), nil
}

func Verify(root, expected string) (Manifest, error) {
	var manifest Manifest
	directory, err := site.OpenDirectory(root)
	if err != nil {
		return manifest, err
	}
	entries, err := directory.ReadDir(3)
	directory.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return manifest, err
	}
	if len(entries) != 2 {
		return manifest, errors.New("bundle must contain only the manifest and the site directory")
	}
	data, err := site.Read(root, manifestName)
	if err != nil {
		return manifest, err
	}
	if site.Digest(data) != expected {
		return manifest, errors.New("bundle manifest SHA-256 does not match the approved digest")
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, fmt.Errorf("reading bundle manifest: %w", err)
	}
	canonical, err := encode(manifest)
	if err != nil || !bytes.Equal(canonical, data) {
		return manifest, errors.New("bundle manifest is not canonical")
	}
	actual, err := site.Copy(filepath.Join(root, "site"), "")
	if err != nil {
		return manifest, err
	}
	if !maps.Equal(manifest.Files, actual) {
		return manifest, errors.New("bundle site files do not match the approved manifest")
	}
	extra, err := extraDirectories(filepath.Join(root, "site"), manifest.Files)
	if err != nil {
		return manifest, err
	}
	if len(extra) != 0 {
		return manifest, errors.New("bundle contains an unapproved empty directory")
	}
	return manifest, nil
}

func extraDirectories(root string, files map[string]string) ([]string, error) {
	expected := map[string]bool{".": true}
	for name := range files {
		for directory := path.Dir(name); directory != "."; directory = path.Dir(directory) {
			expected[directory] = true
		}
	}
	var extra []string
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		directory, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if !expected[directory] {
			extra = append(extra, name)
		}
		return nil
	})
	return extra, err
}

func encode(manifest Manifest) ([]byte, error) {
	if _, ok := manifest.Files["index.html"]; !ok || !ValidRevision(manifest.Revision) || len(manifest.Files) > site.EntryLimit {
		return nil, errors.New("invalid bundle manifest")
	}
	for name := range manifest.Files {
		if name == "." || !fs.ValidPath(name) {
			return nil, errors.New("invalid path in bundle manifest")
		}
	}
	data, err := json.Marshal(manifest)
	return append(data, '\n'), err
}
