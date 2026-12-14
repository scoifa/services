package site

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

const (
	FileLimit      = 1024 * 1024
	siteLimit      = 8 * FileLimit
	EntryLimit     = 128
	DepthLimit     = 8
	directoryFlags = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,79}$`)

var mediaTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".txt": "text/plain; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

func validName(name string) bool {
	return namePattern.MatchString(name) && !strings.HasSuffix(name, ".")
}

func OpenAt(directory *os.File, name string, flags int, mode uint32) (*os.File, error) {
	fd, err := syscall.Openat(int(directory.Fd()), name, flags|syscall.O_CLOEXEC, mode)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

func OpenDirectory(name string) (*os.File, error) {
	fd, err := syscall.Open(filepath.Clean(name), directoryFlags, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

func readSiteFile(directory *os.File, name string) ([]byte, error) {
	var original syscall.Stat_t
	anchored := fmt.Sprintf("/proc/self/fd/%d/%s", directory.Fd(), name)
	if err := syscall.Lstat(anchored, &original); err != nil {
		return nil, err
	}
	if original.Mode&syscall.S_IFMT != syscall.S_IFREG || original.Nlink != 1 {
		return nil, fmt.Errorf("expected a regular file with one link at %q", name)
	}
	// Nonblocking open avoids waiting on a FIFO if the original entry changes.
	file, err := OpenAt(directory, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var info syscall.Stat_t
	if err := syscall.Fstat(int(file.Fd()), &info); err != nil {
		return nil, err
	}
	if info.Mode&syscall.S_IFMT != syscall.S_IFREG || info.Nlink != 1 || info.Dev != original.Dev || info.Ino != original.Ino {
		return nil, fmt.Errorf("file changed while opening %q", name)
	}
	if info.Size > FileLimit {
		return nil, fmt.Errorf("file exceeds 1 MiB at %q", name)
	}
	content, err := io.ReadAll(io.LimitReader(file, FileLimit+1))
	if len(content) > FileLimit {
		return nil, fmt.Errorf("file exceeds 1 MiB at %q", name)
	}
	return content, err
}

func Digest(content []byte) string { return fmt.Sprintf("%x", sha256.Sum256(content)) }

func Copy(source, destination string) (map[string]string, error) {
	directory, err := OpenDirectory(source)
	if err != nil {
		return nil, fmt.Errorf("expected a real site directory: %w", err)
	}
	defer directory.Close()
	files := make(map[string]string)
	entries, total := 0, 0
	var walk func(*os.File, string, int) error
	walk = func(dir *os.File, relative string, depth int) error {
		if depth > DepthLimit {
			return errors.New("site directories are nested more than eight levels deep")
		}
		listing, err := dir.ReadDir(EntryLimit - entries + 1)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		entries += len(listing)
		if entries > EntryLimit {
			return errors.New("site exceeds 128 files and directories")
		}
		for _, entry := range listing {
			name := entry.Name()
			if !validName(name) {
				return fmt.Errorf("unsupported file or directory name %q", name)
			}
			rel := path.Join(relative, name)
			target := filepath.Join(destination, rel)
			if entry.IsDir() {
				child, err := OpenAt(dir, name, directoryFlags, 0)
				if err != nil {
					return err
				}
				if destination != "" {
					err = os.Mkdir(target, 0o700)
				}
				if err == nil {
					err = walk(child, rel, depth+1)
				}
				child.Close()
				if err != nil {
					return err
				}
				continue
			}
			suffix := strings.ToLower(path.Ext(name))
			media, ok := mediaTypes[suffix]
			if !ok {
				return fmt.Errorf("unsupported static file type at %q", name)
			}
			if entry.Type() != 0 {
				return fmt.Errorf("expected a regular file at %q", name)
			}
			content, err := readSiteFile(dir, name)
			if err != nil {
				return err
			}
			if strings.HasPrefix(media, "text/") && !utf8.Valid(content) {
				return fmt.Errorf("use UTF-8 text in %q", name)
			}
			total += len(content)
			if total > siteLimit {
				return errors.New("site exceeds 8 MiB in total")
			}
			if rel == "index.html" && len(content) == 0 {
				return errors.New("a site needs a nonempty index.html at its root")
			}
			files[rel] = Digest(content)
			if destination != "" {
				if err := os.WriteFile(target, content, 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(directory, "", 0); err != nil {
		return nil, err
	}
	if _, ok := files["index.html"]; !ok {
		return nil, errors.New("a site needs a nonempty index.html at its root")
	}
	return files, nil
}

func Read(root, relative string) ([]byte, error) {
	parts := strings.Split(relative, "/")
	for _, name := range parts {
		if !validName(name) {
			return nil, fmt.Errorf("unsupported file or directory name %q", name)
		}
	}
	directory, err := OpenDirectory(root)
	if err != nil {
		return nil, err
	}
	for _, name := range parts[:len(parts)-1] {
		child, err := OpenAt(directory, name, directoryFlags, 0)
		directory.Close()
		if err != nil {
			return nil, err
		}
		directory = child
	}
	defer directory.Close()
	return readSiteFile(directory, parts[len(parts)-1])
}
