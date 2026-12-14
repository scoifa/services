package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoifa/services/internal/bundle"
)

func TestBundleOnlySealsApprovedFiles(t *testing.T) {
	e := newExercise(t)
	artifact := filepath.Join(e.work, "artifact")
	e.command(0, "submit", "sample", sample)
	e.command(1, "bundle", "sample", artifact)
	e.command(0, "submit", "declined", sample)
	e.command(0, "reject", "declined")
	e.command(1, "bundle", "declined", artifact)
	if _, err := os.Lstat(artifact); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed bundle left a final path: %v", err)
	}
	e.command(0, "approve", "sample")
	saved := readFixture(t, filepath.Join(e.root, "state.json"))
	sha := strings.TrimSpace(e.command(0, "bundle", "sample", artifact))
	manifest, err := bundle.Verify(artifact, sha)
	if err != nil || manifest.Revision != "sample" || len(manifest.Files) != 2 {
		t.Fatalf("manifest = %+v, error = %v", manifest, err)
	}
	for _, name := range []string{"index.html", "style.css"} {
		if !bytes.Equal(readFixture(t, filepath.Join(artifact, "site", name)), readFixture(t, filepath.Join(sample, name))) {
			t.Fatalf("bundle changed %s", name)
		}
	}
	second := filepath.Join(e.work, "second")
	if again := strings.TrimSpace(e.command(0, "bundle", "sample", second)); again != sha {
		t.Fatalf("repeat bundle SHA = %q, want %q", again, sha)
	}
	e.command(1, "bundle", "sample", artifact)
	if _, err := bundle.Verify(artifact, sha); err != nil {
		t.Fatalf("existing artifact changed: %v", err)
	}
	if !bytes.Equal(saved, readFixture(t, filepath.Join(e.root, "state.json"))) {
		t.Fatal("sealing changed the review state")
	}
	var snapshot string
	if err := newPublisher(e.root).locked(func(data *catalog) error {
		snapshot = *data.Revisions["sample"].Snapshot
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(e.root, snapshot, "index.html"), "<h1>Changed after approval</h1>")
	e.command(1, "bundle", "sample", filepath.Join(e.work, "changed"))
}

func TestBundleRejectsLegacyApprovalWithoutHashes(t *testing.T) {
	e := newExercise(t)
	if err := os.MkdirAll(filepath.Join(e.root, "legacy"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(e.root, "legacy", "index.html"), "<h1>Previously approved</h1>")
	writeFixture(t, filepath.Join(e.root, "state.json"), `{"current":null,"revisions":{"legacy":"approved"}}`)
	if output := e.command(1, "bundle", "legacy", filepath.Join(e.work, "bundle")); !strings.Contains(output, "recorded approval hashes") {
		t.Fatal(output)
	}
	e.command(0, "export", "legacy", filepath.Join(e.work, "export"))
}

func TestBundleCanonicalizesEmptyDirectories(t *testing.T) {
	e := newExercise(t)
	for _, dir := range []string{"empty/child", "notes"} {
		if err := os.MkdirAll(filepath.Join(e.source, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(t, filepath.Join(e.source, "notes", "hello.txt"), "approved note")
	e.command(0, "submit", "sample", e.source)
	e.command(0, "approve", "sample")
	ordinary := filepath.Join(e.work, "ordinary")
	e.command(0, "export", "sample", ordinary)
	if _, err := os.Stat(filepath.Join(ordinary, "empty", "child")); err != nil {
		t.Fatalf("normal export must retain the original directories: %v", err)
	}
	sealed := filepath.Join(e.work, "sealed")
	sha := strings.TrimSpace(e.command(0, "bundle", "sample", sealed))
	manifest, err := bundle.Verify(sealed, sha)
	if err != nil || manifest.Files["notes/hello.txt"] == "" {
		t.Fatalf("bundle did not retain the approved nested asset: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sealed, "site", "empty")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("bundle retained an empty directory: %v", err)
	}
	if err := os.Mkdir(filepath.Join(sealed, "site", "extra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Verify(sealed, sha); err == nil {
		t.Fatal("verified a bundle with an extra empty directory")
	}
}
