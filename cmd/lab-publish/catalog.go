package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/scoifa/services/internal/bundle"
	static "github.com/scoifa/services/internal/site"
)

var (
	snapshotPattern = regexp.MustCompile(`^\.snapshot-[a-z0-9_]{1,32}$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type revision struct {
	Status   string            `json:"status"`
	Snapshot *string           `json:"snapshot"`
	Files    map[string]string `json:"files"`
}

func (r revision) MarshalJSON() ([]byte, error) {
	if r.Files == nil {
		return json.Marshal(r.Status)
	}
	type record revision
	return json.Marshal(record(r))
}

func (r *revision) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &r.Status)
	}
	if err := requireKeys(data, "status", "snapshot", "files"); err != nil {
		return err
	}
	type record revision
	if err := json.Unmarshal(data, (*record)(r)); err != nil {
		return err
	}
	if r.Snapshot != nil && !snapshotPattern.MatchString(*r.Snapshot) {
		return errors.New("invalid snapshot name")
	}
	if _, ok := r.Files["index.html"]; !ok || len(r.Files) > static.EntryLimit {
		return errors.New("invalid snapshot manifest")
	}
	for _, hash := range r.Files {
		if !digestPattern.MatchString(hash) {
			return errors.New("invalid snapshot hash")
		}
	}
	return nil
}

func requireKeys(data []byte, keys ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || len(fields) != len(keys) {
		return errors.New("unsupported state catalog format")
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return errors.New("unsupported state catalog format")
		}
	}
	return nil
}

type catalog struct {
	Current   *string             `json:"current"`
	Revisions map[string]revision `json:"revisions"`
}

type publisher struct {
	root   string
	rename func(string, string) error
	copy   func(string, string) (map[string]string, error)
}

func newPublisher(root string) publisher {
	// Linux rename can replace the empty directory reserved for an export.
	return publisher{root: root, rename: syscall.Rename, copy: static.Copy}
}

func (p publisher) locked(action func(*catalog) error) error {
	if err := os.Mkdir(p.root, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	directory, err := static.OpenDirectory(p.root)
	if err != nil {
		return fmt.Errorf("use an owner-only state directory on the Linux filesystem: %w", err)
	}
	defer directory.Close()
	var stateInfo syscall.Stat_t
	if err := syscall.Fstat(int(directory.Fd()), &stateInfo); err != nil {
		return err
	}
	if stateInfo.Uid != uint32(os.Getuid()) || stateInfo.Mode&0o077 != 0 {
		return errors.New("use an owner-only state directory on the Linux filesystem")
	}
	lock, err := static.OpenAt(directory, ".lock", syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := checkCatalogFile(lock); err != nil {
		return err
	}
	fd := int(lock.Fd())
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return err
	}
	defer syscall.Flock(fd, syscall.LOCK_UN)
	data, err := loadCatalog(directory)
	if err != nil {
		return err
	}
	return action(data)
}

func checkCatalogFile(file *os.File) error {
	var info syscall.Stat_t
	if err := syscall.Fstat(int(file.Fd()), &info); err != nil {
		return err
	}
	if info.Mode&syscall.S_IFMT != syscall.S_IFREG || info.Nlink != 1 {
		return fmt.Errorf("expected a regular state file with one link at %q", file.Name())
	}
	return nil
}

func loadCatalog(directory *os.File) (*catalog, error) {
	file, err := static.OpenAt(directory, "state.json", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return &catalog{Revisions: make(map[string]revision)}, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if err := checkCatalogFile(file); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	var data catalog
	if !utf8.Valid(raw) || requireKeys(raw, "current", "revisions") != nil || json.Unmarshal(raw, &data) != nil || data.Revisions == nil {
		return nil, errors.New("state catalog is unreadable or has an unsupported format")
	}
	for name, entry := range data.Revisions {
		if !bundle.ValidRevision(name) || !hasStatus(entry, "pending", "approved", "rejected", "published") {
			return nil, errors.New("state catalog has invalid revision information")
		}
	}
	if data.Current != nil && data.Revisions[*data.Current].Status != "published" {
		return nil, errors.New("state catalog has an invalid current release")
	}
	return &data, nil
}

func (p publisher) save(data *catalog) error {
	file, err := os.CreateTemp(p.root, ".catalog-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(data)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return p.rename(file.Name(), filepath.Join(p.root, "state.json"))
}

func hasStatus(entry revision, statuses ...string) bool {
	for _, status := range statuses {
		if entry.Status == status {
			return true
		}
	}
	return false
}

func (p publisher) site(name string, entry revision) string {
	if entry.Snapshot != nil {
		name = *entry.Snapshot
	}
	return filepath.Join(p.root, name)
}

func verifySite(expected, actual map[string]string) error {
	if expected != nil && !maps.Equal(expected, actual) {
		return errors.New("stored revision files have changed. Submit a new revision")
	}
	return nil
}

func (p publisher) submit(name, source string) error {
	return p.locked(func(data *catalog) error {
		if _, exists := data.Revisions[name]; exists {
			return fmt.Errorf("revision %q already exists. Pick a new name", name)
		}
		if _, err := os.Lstat(filepath.Join(p.root, name)); err == nil {
			return fmt.Errorf("state path for %q already exists. Pick a new name", name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		site, err := os.MkdirTemp(p.root, ".snapshot-")
		if err != nil {
			return err
		}
		files, err := static.Copy(source, site)
		if err == nil {
			snapshot := filepath.Base(site)
			data.Revisions[name] = revision{Status: "pending", Snapshot: &snapshot, Files: files}
			err = p.save(data)
		}
		if err != nil {
			os.RemoveAll(site)
		}
		return err
	})
}

type transition struct {
	from, to string
	current  bool
}

var releaseTransitions = map[string]transition{
	"approve": {"pending", "approved", false}, "reject": {"pending", "rejected", false},
	"publish": {"approved", "published", true}, "rollback": {"published", "published", true},
}

func (p publisher) release(name, command string) error {
	change := releaseTransitions[command]
	return p.locked(func(data *catalog) error {
		entry := data.Revisions[name]
		if entry.Status != change.from {
			return fmt.Errorf("%s requires a %s revision. Check %q", command, change.from, name)
		}
		if command != "reject" {
			files, err := static.Copy(p.site(name, entry), "")
			if err != nil {
				return err
			}
			if err := verifySite(entry.Files, files); err != nil {
				return err
			}
			entry.Files = files
		}
		entry.Status = change.to
		if change.current {
			data.Current = &name
		}
		data.Revisions[name] = entry
		return p.save(data)
	})
}

func (p publisher) export(name, destination string) error {
	_, err := p.writeArtifact(name, destination, false)
	return err
}

func (p publisher) writeArtifact(name, destination string, seal bool) (string, error) {
	action := "export"
	if seal {
		action = "bundle"
	}
	var sha string
	err := p.locked(func(data *catalog) error {
		entry := data.Revisions[name]
		if !hasStatus(entry, "approved", "published") {
			return fmt.Errorf("%s requires an approved or published revision. Check %q", action, name)
		}
		if seal && entry.Files == nil {
			return errors.New("bundle requires recorded approval hashes. Submit and approve a new revision")
		}
		root, err := filepath.EvalSymlinks(p.root)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
		if err != nil {
			return err
		}
		destination = filepath.Join(parent, filepath.Base(destination))
		relative, err := filepath.Rel(root, destination)
		if err != nil || (relative != ".." && !strings.HasPrefix(relative, "../")) {
			return fmt.Errorf("%s to a new directory outside the publishing state", action)
		}
		scratch, err := os.MkdirTemp(parent, "."+action+"-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		target := scratch
		if seal {
			target = filepath.Join(scratch, "site")
			if err := os.Mkdir(target, 0o700); err != nil {
				return err
			}
		}
		files, err := p.copy(p.site(name, entry), target)
		if err != nil {
			return err
		}
		if err := verifySite(entry.Files, files); err != nil {
			return err
		}
		if seal {
			sha, err = bundle.Seal(scratch, name, files)
			if err != nil {
				return err
			}
		}
		// Reserve an unused name before replacing the empty directory with the
		// complete export. Concurrent publishers cannot claim the same name.
		if err := os.Mkdir(destination, 0o700); err != nil {
			return err
		}
		if err := p.rename(scratch, destination); err != nil {
			syscall.Rmdir(destination)
			return err
		}
		return nil
	})
	return sha, err
}
