package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	static "github.com/scoifa/services/internal/site"
)

var sample = filepath.Join("..", "..", "samples", "campus-tree-guide")

type exercise struct {
	t                  *testing.T
	work, root, source string
}

func newExercise(t *testing.T) exercise {
	work := t.TempDir()
	e := exercise{t, work, filepath.Join(work, "state"), filepath.Join(work, "source")}
	if err := os.Mkdir(e.source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(e.source, "index.html"), "<h1>Original page</h1>")
	return e
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (e exercise) command(want int, args ...string) string {
	e.t.Helper()
	var stdout, stderr bytes.Buffer
	status := run(append([]string{"--state", e.root}, args...), &stdout, &stderr)
	if status != want {
		e.t.Fatalf("%q returned %d, want %d: %s", args, status, want, stderr.String())
	}
	if want != 0 {
		return stderr.String()
	}
	return stdout.String()
}

func (e exercise) current() string {
	e.t.Helper()
	var current string
	err := newPublisher(e.root).locked(func(data *catalog) error {
		if data.Current != nil {
			current = *data.Current
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return current
}

func (e exercise) published(name string) {
	e.t.Helper()
	e.command(0, "submit", name, e.source)
	e.command(0, "approve", name)
	e.command(0, "publish", name)
}

func (e exercise) child(mode string, args ...string) (*exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	parameters := append([]string{"-test.run=^TestPublishingChild$", "--", e.root, mode}, args...)
	cmd := exec.CommandContext(ctx, os.Args[0], parameters...)
	cmd.Env = append(os.Environ(), "SCOIFA_TEST_PUBLISHING_CHILD=1")
	return cmd, cancel
}

func TestPublishingChild(t *testing.T) {
	if os.Getenv("SCOIFA_TEST_PUBLISHING_CHILD") != "1" {
		return
	}
	root, mode, args := os.Args[3], os.Args[4], os.Args[5:]
	p := newPublisher(root)
	switch mode {
	case "abort-submit":
		p.rename = func(_, _ string) error { os.Exit(75); return nil }
		if err := p.submit("v2", args[0]); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	case "abort-export":
		p.copy = func(_ string, scratch string) (map[string]string, error) {
			if err := os.WriteFile(filepath.Join(scratch, "index.html"), []byte("partial export"), 0o600); err != nil {
				return nil, err
			}
			os.Exit(75)
			return nil, nil
		}
		if err := p.export("v1", args[0]); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	case "server":
		os.Exit(run(append([]string{"--state", root}, args...), os.Stdout, os.Stderr))
	}
	os.Exit(70)
}

func (e exercise) server(stop os.Signal, args ...string) (string, func()) {
	e.t.Helper()
	cmd, cancel := e.child("server", append(args, "--port", "0")...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		e.t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		e.t.Fatal(err)
	}
	closed := false
	close := func() {
		e.t.Helper()
		if closed {
			return
		}
		closed = true
		defer cancel()
		_ = cmd.Process.Signal(stop)
		if err := cmd.Wait(); err != nil {
			e.t.Errorf("server exited with %v: %s", err, stderr.String())
		}
	}
	e.t.Cleanup(close)
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(address, "http://127.0.0.1:") {
		e.t.Fatalf("listener failed to start: %q, %v", address, err)
	}
	return strings.TrimSpace(address), close
}

func request(t *testing.T, address, path, method, host string) (*http.Response, string) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(method, strings.TrimSuffix(address, "/")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func TestReviewPublishRollbackAndExport(t *testing.T) {
	e := newExercise(t)
	e.command(0, "submit", "v1", e.source)
	e.command(1, "publish", "v1")
	e.command(1, "rollback", "v1")
	e.command(1, "export", "v1", filepath.Join(e.work, "early"))
	e.command(0, "approve", "v1")
	e.command(0, "publish", "v1")
	address, stop := e.server(syscall.SIGTERM, "serve")
	assertPage := func(expected string) {
		t.Helper()
		response, body := request(t, address, "/", "GET", "")
		if response.StatusCode != 200 || body != expected {
			t.Fatalf("served %d, %q", response.StatusCode, body)
		}
	}
	assertPage("<h1>Original page</h1>")
	writeFixture(t, filepath.Join(e.source, "index.html"), "<h1>Changed page</h1>")
	e.command(0, "submit", "declined", e.source)
	e.command(0, "reject", "declined")
	e.command(1, "approve", "declined")
	e.command(1, "publish", "declined")
	e.command(1, "preview", "declined")
	assertPage("<h1>Original page</h1>")
	e.command(0, "submit", "v2", e.source)
	e.command(0, "approve", "v2")
	e.command(1, "rollback", "v2")
	e.command(0, "publish", "v2")
	assertPage("<h1>Changed page</h1>")
	e.command(0, "rollback", "v1")
	assertPage("<h1>Original page</h1>")
	stop()
	target := filepath.Join(e.work, "export")
	e.command(0, "export", "v1", target)
	e.command(1, "export", "v2", target)
	if expected := "<h1>Original page</h1>"; string(readFixture(t, filepath.Join(target, "index.html"))) != expected {
		t.Fatal("export did not preserve the original page")
	}
	empty := filepath.Join(e.work, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	e.command(1, "export", "v1", empty)
	if entries, err := os.ReadDir(empty); err != nil || len(entries) != 0 {
		t.Fatalf("existing empty directory changed: %v %v", entries, err)
	}
	e.command(1, "export", "v1", filepath.Join(e.root, "forbidden"))
}

func TestPreviewBoundariesAndSignalCleanup(t *testing.T) {
	e := newExercise(t)
	e.command(0, "submit", "demo", sample)
	address, stop := e.server(os.Interrupt, "preview", "demo")
	if copies, _ := filepath.Glob(filepath.Join(e.root, ".preview-*")); len(copies) != 1 {
		t.Fatalf("expected one preview copy, got %v", copies)
	}
	response, page := request(t, address, "/", "GET", "")
	if response.StatusCode != 200 || !strings.Contains(page, "Campus Tree Guide") ||
		!strings.Contains(response.Header.Get("Content-Security-Policy"), "sandbox; default-src 'none'") ||
		response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatalf("unexpected preview: %d, %v", response.StatusCode, response.Header)
	}
	for _, test := range []struct {
		path, method, host string
		status             int
	}{
		{"/style.css", "GET", "", 200}, {"/", "HEAD", "", 200}, {"/../index.html", "GET", "", 404},
		{"/%2e%2e/index.html", "GET", "", 404}, {"/%2fetc%2fpasswd", "GET", "", 404}, {"/state.json", "GET", "", 404},
		{"/missing.txt", "GET", "", 404}, {"/", "GET", "other.invalid", 400}, {"/", "POST", "", 501},
	} {
		response, body := request(t, address, test.path, test.method, test.host)
		if response.StatusCode != test.status || (test.method == "HEAD" && body != "") {
			t.Errorf("%s %s gave %d, want %d", test.method, test.path, response.StatusCode, test.status)
		}
	}
	e.command(0, "reject", "demo")
	if response, _ := request(t, address, "/", "GET", ""); response.StatusCode != 404 {
		t.Fatal("rejected preview remains visible")
	}
	stop()
	if copies, _ := filepath.Glob(filepath.Join(e.root, ".preview-*")); len(copies) != 0 {
		t.Fatalf("temporary previews remain: %v", copies)
	}
	client := &http.Client{Timeout: time.Second}
	if response, err := client.Get(address); err == nil {
		response.Body.Close()
		t.Fatal("listener remains open")
	}
}

func TestCatalogCommitFailureAndInterruptedOperations(t *testing.T) {
	e := newExercise(t)
	e.published("v1")
	saved := readFixture(t, filepath.Join(e.root, "state.json"))
	p := newPublisher(e.root)
	failed := errors.New("fixture catalog rename failure")
	p.rename = func(_, _ string) error { return failed }
	if err := p.submit("failed", e.source); !errors.Is(err, failed) {
		t.Fatalf("submission error = %v", err)
	}
	for pattern, want := range map[string]int{".catalog-*": 0, ".snapshot-*": 1} {
		if leftover, _ := filepath.Glob(filepath.Join(e.root, pattern)); len(leftover) != want {
			t.Fatalf("unexpected %s files: %v", pattern, leftover)
		}
	}
	target := filepath.Join(e.work, "export")
	for _, item := range []struct{ mode, argument string }{{"abort-submit", e.source}, {"abort-export", target}} {
		cmd, cancel := e.child(item.mode, item.argument)
		output, err := cmd.CombinedOutput()
		cancel()
		var exited *exec.ExitError
		if !errors.As(err, &exited) || exited.ExitCode() != 75 {
			t.Fatalf("%s: %v, %s", item.mode, err, output)
		}
		if !bytes.Equal(readFixture(t, filepath.Join(e.root, "state.json")), saved) {
			t.Fatal("interruption changed the catalog")
		}
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted copy exposed final path: %v", err)
	}
	e.command(0, "export", "v1", target)
	if !bytes.Equal(readFixture(t, filepath.Join(target, "index.html")), readFixture(t, filepath.Join(e.source, "index.html"))) {
		t.Fatal("retried export differs from source")
	}
	e.command(0, "submit", "v2", e.source)
	e.command(0, "approve", "v2")
	if err := p.release("v2", "publish"); !errors.Is(err, failed) || e.current() != "v1" {
		t.Fatalf("failed publication changed the release: %v", err)
	}
	e.command(0, "publish", "v2")
	if e.current() != "v2" {
		t.Fatal("retried publication did not update current release")
	}
}

func TestIntakeRejectsUnsafePathsAndBudgets(t *testing.T) {
	e := newExercise(t)
	e.published("v1")
	saved := readFixture(t, filepath.Join(e.root, "state.json"))
	index := filepath.Join(e.source, "index.html")
	e.command(2, "submit", "../escape", e.source)
	e.command(1, "submit", "v1", e.source)
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if got := e.command(1, "submit", "missing", e.source); !strings.Contains(got, "index.html") {
		t.Fatal(got)
	}
	writeFixture(t, index, "\xff\x00")
	if got := e.command(1, "submit", "invalid", e.source); !strings.Contains(got, "UTF-8") {
		t.Fatal(got)
	}
	writeFixture(t, index, strings.Repeat("a", static.FileLimit+1))
	if got := e.command(1, "submit", "big", e.source); !strings.Contains(got, "1 MiB") {
		t.Fatal(got)
	}
	writeFixture(t, index, "<h1>Valid</h1>")
	outside := filepath.Join(e.work, "outside.html")
	writeFixture(t, outside, "outside page")
	for _, create := range []func(string) error{
		func(name string) error { return os.Symlink(outside, name) },
		func(name string) error { return os.Link(outside, name) },
		func(name string) error { return syscall.Mkfifo(name, 0o600) },
		func(name string) error { return os.Symlink(e.work, name) },
	} {
		name := filepath.Join(e.source, "outside.html")
		if err := create(name); err != nil {
			t.Fatal(err)
		}
		e.command(1, "submit", "unsafe", e.source)
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	sourceLink := filepath.Join(e.work, "source-link")
	if err := os.Symlink(e.source, sourceLink); err != nil {
		t.Fatal(err)
	}
	e.command(1, "submit", "root-link", sourceLink+"/")
	if err := os.Mkdir(filepath.Join(e.root, "occupied"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.command(1, "submit", "occupied", e.source)
	for _, name := range []string{"script.js", ".hidden.txt", "trailing."} {
		invalid := filepath.Join(e.source, name)
		writeFixture(t, invalid, "")
		e.command(1, "submit", "unsupported", e.source)
		if err := os.Remove(invalid); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		count             int
		content, expected string
	}{
		{8, strings.Repeat("x", static.FileLimit), "8 MiB"}, {static.EntryLimit, "", "128"},
	} {
		for i := range test.count {
			writeFixture(t, filepath.Join(e.source, fmt.Sprintf("asset-%d.png", i)), test.content)
		}
		if got := e.command(1, "submit", "budget", e.source); !strings.Contains(got, test.expected) {
			t.Fatal(got)
		}
		for i := range test.count {
			if err := os.Remove(filepath.Join(e.source, fmt.Sprintf("asset-%d.png", i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	nested := filepath.Join(e.source, strings.Repeat("level/", static.DepthLimit+1))
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := e.command(1, "submit", "deep", e.source); !strings.Contains(got, "eight levels") {
		t.Fatal(got)
	}
	if !bytes.Equal(readFixture(t, filepath.Join(e.root, "state.json")), saved) {
		t.Fatal("malformed submissions changed the current release")
	}
	if snapshots, _ := filepath.Glob(filepath.Join(e.root, ".snapshot-*")); len(snapshots) != 1 {
		t.Fatalf("malformed submissions left snapshots: %v", snapshots)
	}
}

func TestExistingCatalogsAndSnapshotIntegrity(t *testing.T) {
	e := newExercise(t)
	if err := os.Mkdir(e.root, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(e.root, "legacy")
	snapshotName := ".snapshot-python_1"
	snapshot := filepath.Join(e.root, snapshotName)
	for _, directory := range []string{legacy, snapshot} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const original = "<h1>Python snapshot</h1>"
	const css = "body { color: black; }"
	writeFixture(t, filepath.Join(legacy, "index.html"), "<h1>Legacy</h1>")
	writeFixture(t, filepath.Join(snapshot, "index.html"), original)
	style := filepath.Join(snapshot, "style.css")
	writeFixture(t, style, css)
	writeFixture(t, filepath.Join(e.root, "state.json"), fmt.Sprintf(
		`{"current": "legacy", "revisions": {"legacy": "published", "python": {"status": "approved", "snapshot": %q, "files": {"index.html": %q, "style.css": %q}}}}`,
		snapshotName, static.Digest([]byte(original)), static.Digest([]byte(css)),
	))
	address, _ := e.server(syscall.SIGTERM, "serve")
	if _, body := request(t, address, "/", "GET", ""); !strings.Contains(body, "Legacy") {
		t.Fatal(body)
	}
	e.command(0, "export", "legacy", filepath.Join(e.work, "first"))
	writeFixture(t, style, "changed")
	e.command(1, "export", "python", filepath.Join(e.work, "changed"))
	e.command(1, "publish", "python")
	if e.current() != "legacy" {
		t.Fatal("changed snapshot replaced the release")
	}
	writeFixture(t, style, css)
	e.command(0, "publish", "python")
	if _, body := request(t, address, "/style.css", "GET", ""); body != css {
		t.Fatal(body)
	}
	writeFixture(t, style, "changed again")
	if response, _ := request(t, address, "/style.css", "GET", ""); response.StatusCode != 404 {
		t.Fatal("replaced asset was served")
	}
	e.command(0, "rollback", "legacy")
	if _, body := request(t, address, "/", "GET", ""); !strings.Contains(body, "Legacy") {
		t.Fatal(body)
	}
	if data := readFixture(t, filepath.Join(e.root, "state.json")); !bytes.Contains(data, []byte(`"snapshot":null`)) {
		t.Fatal("rollback did not upgrade the legacy revision with a manifest")
	}
}

func TestParallelSubmissionsKeepBothRevisions(t *testing.T) {
	e := newExercise(t)
	p := newPublisher(e.root)
	result := make(chan error, 2)
	for _, name := range []string{"v1", "v2"} {
		go func() { result <- p.submit(name, e.source) }()
	}
	for range 2 {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	e.command(0, "approve", "v1")
	e.command(0, "approve", "v2")
}
