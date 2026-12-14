from contextlib import contextmanager
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import select
import shutil
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from urllib.parse import urlsplit

import lab_publish as lab


ROOT = Path(__file__).resolve().parents[1]
SAMPLE = ROOT / "samples" / "campus-tree-guide"


class PublishingTest(unittest.TestCase):
    def setUp(self):
        workspace = tempfile.TemporaryDirectory()
        self.addCleanup(workspace.cleanup)
        self.work = Path(workspace.name)
        self.state = self.work / "state"
        self.source = self.work / "source"
        self.source.mkdir()
        self.index = self.source / "index.html"
        self.index.write_bytes((SAMPLE / "index.html").read_bytes())

    def arguments(self, *arguments):
        return [sys.executable, "-B", str(ROOT / "lab_publish.py"), "--state", str(self.state), *map(str, arguments)]

    def cli(self, *arguments, success=True):
        result = subprocess.run(self.arguments(*arguments), capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode == 0, success, result.stderr)
        return result

    def current(self):
        return json.loads((self.state / "state.json").read_text(encoding="utf-8"))["current"]

    @contextmanager
    def server(self, *arguments, stop_signal=signal.SIGTERM):
        process = subprocess.Popen(
            self.arguments(*arguments, "--port", 0), text=True,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        try:
            self.assertTrue(select.select([process.stdout], [], [], 8)[0], "Server startup timed out")
            address = urlsplit(process.stdout.readline().strip())
            self.assertEqual(address.hostname, "127.0.0.1")
            self.assertGreater(address.port, 0)
            yield address.port
        finally:
            if process.poll() is None:
                process.send_signal(stop_signal)
            try:
                _, errors = process.communicate(timeout=8)
            except subprocess.TimeoutExpired:
                process.kill()
                process.communicate()
                self.fail("Server cleanup timed out")
            self.assertEqual(process.returncode, 0, errors)

    def request(self, port, path="/", method="GET", headers=None):
        connection = HTTPConnection("127.0.0.1", port, timeout=5)
        try:
            connection.request(method, path, headers=headers or {})
            response = connection.getresponse()
            return response.status, dict(response.getheaders()), response.read()
        finally:
            connection.close()

    def test_review_publish_reject_rollback_and_export(self):
        original = self.index.read_bytes()
        self.cli("submit", "v1", self.source)
        self.cli("publish", "v1", success=False)
        self.cli("rollback", "v1", success=False)
        self.cli("export", "v1", self.work / "too-early", success=False)
        self.cli("approve", "v1")
        self.cli("publish", "v1")
        self.index.write_bytes(b"<h1>Changed page</h1>")
        with self.server("serve") as port:
            self.assertEqual(self.request(port)[2], original)
            self.cli("submit", "declined", self.source)
            self.cli("reject", "declined")
            self.cli("approve", "declined", success=False)
            self.cli("publish", "declined", success=False)
            self.cli("preview", "declined", success=False)
            self.assertEqual(self.request(port)[2], original)

            self.cli("submit", "v2", self.source)
            self.cli("approve", "v2")
            self.cli("rollback", "v2", success=False)
            self.cli("publish", "v2")
            self.assertEqual(self.request(port)[2], b"<h1>Changed page</h1>")
            self.cli("rollback", "v1")
            self.assertEqual(self.request(port)[2], original)

        exported = self.work / "exported"
        self.cli("export", "v1", exported)
        self.assertEqual((exported / "index.html").read_bytes(), original)
        self.cli("export", "v2", exported, success=False)
        self.assertEqual((exported / "index.html").read_bytes(), original)
        empty = self.work / "empty"
        empty.mkdir()
        self.cli("export", "v1", empty, success=False)
        self.assertEqual(list(empty.iterdir()), [])
        self.cli("export", "v1", self.state / "v1" / "exported", success=False)
        self.assertFalse((self.state / "v1" / "exported").exists())

    def test_preview_boundaries_and_cleanup(self):
        self.cli("submit", "demo", SAMPLE)
        with self.server("preview", "demo", stop_signal=signal.SIGINT) as port:
            self.assertEqual(len(list(self.state.glob(".preview-*"))), 1)
            status, headers, page = self.request(port)
            self.assertEqual(status, 200)
            self.assertIn(b"Campus Tree Guide", page)
            self.assertIn("sandbox;", headers["Content-Security-Policy"])
            self.assertIn("default-src 'none'", headers["Content-Security-Policy"])
            self.assertEqual(headers["Cache-Control"], "no-store")
            self.assertEqual(self.request(port, "/style.css")[0], 200)
            self.assertEqual(self.request(port, method="HEAD")[2], b"")
            for path in ("/../index.html", "/%2e%2e/index.html", "/%2fetc%2fpasswd", "/state.json", "/missing.txt"):
                with self.subTest(path=path):
                    self.assertEqual(self.request(port, path)[0], 404)
            self.assertEqual(self.request(port, headers={"Host": "other.invalid"})[0], 400)
            self.assertEqual(self.request(port, method="POST")[0], 501)
            self.cli("reject", "demo")
            self.assertEqual(self.request(port)[0], 404)
        self.assertEqual(list(self.state.glob(".preview-*")), [])
        with self.assertRaises(OSError):
            self.request(port)

    def test_malformed_submissions_leave_current_release(self):
        self.cli("submit", "v1", self.source)
        self.cli("approve", "v1")
        self.cli("publish", "v1")
        saved = (self.state / "state.json").read_bytes()
        snapshots = set(self.state.glob(".snapshot-*"))
        self.cli("submit", "../escape", self.source, success=False)
        self.cli("submit", "v1", self.source, success=False)
        self.index.unlink()
        self.assertIn("index.html", self.cli("submit", "missing", self.source, success=False).stderr)
        self.index.write_bytes(b"\xff\x00")
        self.assertIn("UTF-8", self.cli("submit", "invalid", self.source, success=False).stderr)
        self.index.write_bytes(b"<h1>UTF-8</h1>")
        script = self.source / "unsafe.js"
        script.write_bytes(b"")
        self.cli("submit", "script", self.source, success=False)
        script.unlink()
        self.index.write_bytes(b"x" * (lab.FILE_LIMIT + 1))
        self.assertIn("1 MiB", self.cli("submit", "big", self.source, success=False).stderr)
        self.assertEqual(self.current(), "v1")
        self.assertEqual(set(self.state.glob(".snapshot-*")), snapshots)
        self.assertEqual((self.state / "state.json").read_bytes(), saved)

    def test_refuses_unsafe_entries_and_existing_directories(self):
        away = self.work / "away.html"
        away.write_text("Synthetic outside file", encoding="utf-8")
        entry = self.source / "outside.html"
        for create in (
            lambda: entry.symlink_to(away),
            lambda: os.link(away, entry),
            lambda: os.mkfifo(entry),
        ):
            create()
            self.cli("submit", "unsafe", self.source, success=False)
            entry.unlink()
        (self.source / "directory").symlink_to(self.work, target_is_directory=True)
        self.cli("submit", "directory-link", self.source, success=False)
        (self.source / "directory").unlink()
        (self.work / "source-link").symlink_to(self.source, target_is_directory=True)
        self.cli("submit", "root-link", self.work / "source-link", success=False)
        hold = self.state / "occupied"
        hold.mkdir()
        self.cli("submit", "occupied", self.source, success=False)
        self.assertTrue(hold.is_dir())
        self.assertFalse((self.state / "unsafe").exists())

    def test_failed_catalog_commit_leaves_prior_release(self):
        self.cli("submit", "v1", self.source)
        self.cli("approve", "v1")
        self.cli("publish", "v1")
        self.cli("submit", "v2", self.source)
        self.cli("approve", "v2")
        with patch.object(Path, "replace", side_effect=OSError("mock catalog write failure")):
            with self.assertRaisesRegex(OSError, "mock catalog write failure"):
                lab.set_release(self.state, "v2", "publish")
        self.assertEqual(self.current(), "v1")
        self.assertEqual(list(self.state.glob(".catalog-*")), [])
        self.cli("publish", "v2")
        self.assertEqual(self.current(), "v2")

    def test_failed_submission_catalog_commit_can_retry(self):
        self.cli("submit", "v1", self.source)
        self.cli("approve", "v1")
        self.cli("publish", "v1")
        snapshots = set(self.state.glob(".snapshot-*"))
        with patch.object(Path, "replace", side_effect=OSError("mock catalog write failure")):
            with self.assertRaisesRegex(OSError, "mock catalog write failure"):
                lab.submit(self.state, "v2", self.source)
        self.assertEqual(self.current(), "v1")
        self.assertEqual(set(self.state.glob(".snapshot-*")), snapshots)
        self.assertEqual(list(self.state.glob(".catalog-*")), [])
        self.cli("submit", "v2", self.source)

    def test_interrupted_submission_can_retry_without_replacing_release(self):
        self.cli("submit", "v1", self.source)
        self.cli("approve", "v1")
        self.cli("publish", "v1")
        script = """
import os
from pathlib import Path
import sys
from unittest.mock import patch
import lab_publish as lab

with patch.object(Path, 'replace', side_effect=lambda _: os._exit(75)):
    lab.submit(Path(sys.argv[1]), 'v2', Path(sys.argv[2]))
"""
        interrupted = subprocess.run(
            [sys.executable, "-B", "-c", script, self.state, self.source],
            cwd=ROOT, timeout=10,
        )
        self.assertEqual(interrupted.returncode, 75)
        self.assertEqual(self.current(), "v1")
        self.cli("submit", "v2", self.source)

    def test_interrupted_export_leaves_final_path_available(self):
        self.cli("submit", "v1", self.source)
        self.cli("approve", "v1")
        target = self.work / "export"
        script = """
import os
from pathlib import Path
import sys
from unittest.mock import patch
import lab_publish as lab

def stop_during_copy(source, destination):
    (destination / 'index.html').write_bytes(b'partial export test data')
    os._exit(75)

with patch.object(lab, 'copy_site', side_effect=stop_during_copy):
    lab.export(Path(sys.argv[1]), 'v1', Path(sys.argv[2]))
"""
        interrupted = subprocess.run(
            [sys.executable, "-B", "-c", script, self.state, target],
            cwd=ROOT, timeout=10,
        )
        self.assertEqual(interrupted.returncode, 75)
        self.assertFalse(target.exists())
        self.cli("export", "v1", target)
        self.assertEqual((target / "index.html").read_bytes(), self.index.read_bytes())

    def test_refuses_changed_approved_asset(self):
        self.cli("submit", "v1", SAMPLE)
        self.cli("approve", "v1")
        catalog = json.loads((self.state / "state.json").read_text(encoding="utf-8"))
        stored = catalog["revisions"]["v1"]
        snapshot = self.state / (stored["snapshot"] if isinstance(stored, dict) else "v1")
        style = snapshot / "style.css"
        original = style.read_bytes()
        style.write_text("body { color: red; }", encoding="utf-8")
        self.cli("export", "v1", self.work / "changed", success=False)
        self.cli("publish", "v1", success=False)
        self.assertIsNone(self.current())
        style.write_bytes(original)
        self.cli("publish", "v1")
        with self.server("serve") as port:
            self.assertEqual(self.request(port, "/style.css")[2], original)
            style.write_text("body { color: red; }", encoding="utf-8")
            self.assertEqual(self.request(port, "/style.css")[0], 404)
        with self.assertRaises(OSError):
            self.request(port)

    def test_legacy_catalog_can_serve_export_and_rollback(self):
        self.state.mkdir(mode=0o700)
        shutil.copytree(SAMPLE, self.state / "v1")
        legacy = {"current": "v1", "revisions": {"v1": "published"}}
        (self.state / "state.json").write_text(json.dumps(legacy), encoding="utf-8")
        expected = (SAMPLE / "style.css").read_bytes()
        self.cli("export", "v1", self.work / "export")
        self.assertEqual((self.work / "export" / "style.css").read_bytes(), expected)
        with self.server("serve") as port:
            self.assertEqual(self.request(port, "/style.css")[2], expected)
            self.cli("submit", "v2", self.source)
            self.cli("approve", "v2")
            self.cli("publish", "v2")
            self.assertEqual(self.request(port, "/style.css")[0], 404)
            self.cli("rollback", "v1")
            self.assertEqual(self.request(port, "/style.css")[2], expected)

    def test_rejects_site_budget_overruns(self):
        for number in range(8):
            (self.source / f"asset-{number}.png").write_bytes(b"x" * lab.FILE_LIMIT)
        self.assertIn("8 MiB", self.cli("submit", "total", self.source, success=False).stderr)
        for asset in self.source.glob("*.png"):
            asset.unlink()
        for number in range(lab.ENTRY_LIMIT):
            (self.source / f"empty-{number}.txt").touch()
        self.assertIn("128", self.cli("submit", "count", self.source, success=False).stderr)
        for asset in self.source.glob("*.txt"):
            asset.unlink()
        nested = self.source.joinpath(*(f"level-{index}" for index in range(lab.DEPTH_LIMIT + 1)))
        nested.mkdir(parents=True)
        self.assertIn("eight levels", self.cli("submit", "depth", self.source, success=False).stderr)
        self.assertFalse((self.state / "state.json").exists())


if __name__ == "__main__":
    unittest.main()
