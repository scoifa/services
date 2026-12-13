"""Review and publish a synthetic static site on the local workstation."""

import argparse
from contextlib import ExitStack, contextmanager
import fcntl
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import re
import shutil
import signal
import stat
import sys
import tempfile
from urllib.parse import unquote, urlsplit


HOST = "127.0.0.1"
FILE_LIMIT = 1024 * 1024
SITE_LIMIT = 8 * FILE_LIMIT
ENTRY_LIMIT = 128
DEPTH_LIMIT = 8
NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,79}\Z")
REVISION = re.compile(r"[a-z0-9][a-z0-9-]{0,39}\Z")
DIRECTORY_FLAGS = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
TYPES = {
    ".html": "text/html; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".txt": "text/plain; charset=utf-8",
    ".png": "image/png",
    ".jpg": "image/jpeg",
    ".jpeg": "image/jpeg",
    ".gif": "image/gif",
    ".webp": "image/webp",
}
CSP = (
    "sandbox; default-src 'none'; style-src {origin} 'unsafe-inline'; "
    "img-src {origin}; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)


class LabError(Exception):
    pass


def read_file(directory, name):
    original = os.stat(name, dir_fd=directory, follow_symlinks=False)
    if not stat.S_ISREG(original.st_mode) or original.st_nlink != 1:
        raise LabError(f"Expected a regular file with one link at {name!r}.")
    # A concurrent replacement with a FIFO must not block the operator.
    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
    descriptor = os.open(name, flags, dir_fd=directory)
    try:
        info = os.fstat(descriptor)
        if (
            not stat.S_ISREG(info.st_mode)
            or info.st_nlink != 1
            or (info.st_dev, info.st_ino) != (original.st_dev, original.st_ino)
        ):
            raise LabError(f"File changed while opening {name!r}.")
        if info.st_size > FILE_LIMIT:
            raise LabError(f"File exceeds 1 MiB at {name!r}.")
        with os.fdopen(descriptor, "rb", closefd=False) as stream:
            content = stream.read(FILE_LIMIT + 1)
    finally:
        os.close(descriptor)
    if len(content) > FILE_LIMIT:
        raise LabError(f"File exceeds 1 MiB at {name!r}.")
    return content


def copy_site(source, destination):
    entries = total = 0

    def copy_tree(directory, target, depth):
        nonlocal entries, total
        if depth > DEPTH_LIMIT:
            raise LabError("Site directories are nested more than eight levels deep.")
        with os.scandir(directory) as listing:
            for entry in listing:
                entries += 1
                if entries > ENTRY_LIMIT:
                    raise LabError("Site exceeds 128 files and directories.")
                name = entry.name
                if not NAME.fullmatch(name) or name.endswith("."):
                    raise LabError(f"Unsupported file or directory name {name!r}.")
                output = target / name
                if entry.is_dir(follow_symlinks=False):
                    child = os.open(name, DIRECTORY_FLAGS, dir_fd=directory)
                    try:
                        output.mkdir(mode=0o700)
                        copy_tree(child, output, depth + 1)
                    finally:
                        os.close(child)
                    continue
                suffix = output.suffix.lower()
                if suffix not in TYPES:
                    raise LabError(f"Unsupported static file type at {name!r}.")
                content = read_file(directory, name)
                if suffix in {".html", ".css", ".txt"}:
                    try:
                        content.decode("utf-8")
                    except UnicodeDecodeError as error:
                        raise LabError(f"Use UTF-8 text in {name!r}.") from error
                total += len(content)
                if total > SITE_LIMIT:
                    raise LabError("Site exceeds 8 MiB in total.")
                output.write_bytes(content)

    try:
        directory = os.open(source, DIRECTORY_FLAGS)
    except (NotADirectoryError, FileNotFoundError) as error:
        raise LabError(f"Expected a real site directory at {source}.") from error
    try:
        copy_tree(directory, destination, 0)
    finally:
        os.close(directory)
    index = destination / "index.html"
    if not index.is_file() or not index.stat().st_size:
        raise LabError("A site needs a nonempty index.html at its root.")


@contextmanager
def catalog(root):
    root.mkdir(mode=0o700, exist_ok=True)
    info = root.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
        raise LabError("Use an owner-only state directory on the Linux filesystem.")
    flags = os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(root / ".lock", flags, 0o600), "rb+") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        try:
            data = json.loads((root / "state.json").read_text(encoding="utf-8"))
        except FileNotFoundError:
            data = {"current": None, "revisions": {}}
        except ValueError as error:
            raise LabError("State catalog is unreadable. Use a fresh demo state directory.") from error
        if not isinstance(data, dict) or set(data) != {"current", "revisions"}:
            raise LabError("State catalog has an unsupported format.")
        revisions = data["revisions"]
        current = data["current"]
        if (
            not isinstance(revisions, dict)
            or any(
                not REVISION.fullmatch(name) or status not in ("pending", "approved", "rejected", "published")
                for name, status in revisions.items()
            )
            or (current is not None and (not isinstance(current, str) or revisions.get(current) != "published"))
        ):
            raise LabError("State catalog has invalid revision information.")
        yield data


def save_catalog(root, data):
    stream = tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=root, prefix=".catalog-", delete=False)
    pending = Path(stream.name)
    try:
        with stream:
            json.dump(data, stream, sort_keys=True)
            stream.flush()
            os.fsync(stream.fileno())
        pending.replace(root / "state.json")
    except BaseException:
        pending.unlink(missing_ok=True)
        raise


def submit(root, revision, source):
    with catalog(root) as data:
        if revision in data["revisions"]:
            raise LabError(f"Revision {revision!r} already exists. Pick a new name.")
        destination = root / revision
        if destination.exists() or destination.is_symlink():
            raise LabError(f"State path for {revision!r} already exists. Pick a new name.")
        with tempfile.TemporaryDirectory(dir=root, prefix=".submit-") as scratch:
            site = Path(scratch) / "site"
            site.mkdir(mode=0o700)
            copy_site(source, site)
            site.rename(destination)
            data["revisions"][revision] = "pending"
            try:
                save_catalog(root, data)
            except OSError:
                shutil.rmtree(destination)
                raise


def set_release(root, revision, command):
    needed, updated = {
        "approve": ("pending", "approved"),
        "reject": ("pending", "rejected"),
        "publish": ("approved", "published"),
        "rollback": ("published", "published"),
    }[command]
    with catalog(root) as data:
        if data["revisions"].get(revision) != needed:
            raise LabError(f"{command.capitalize()} requires a {needed} revision. Check {revision!r}.")
        if command in ("publish", "rollback"):
            site_file(root / revision, ["index.html"])
            data["current"] = revision
        data["revisions"][revision] = updated
        save_catalog(root, data)


def export(root, revision, destination):
    if destination.resolve().is_relative_to(root.resolve()):
        raise LabError("Export to a new directory outside the publishing state.")
    with catalog(root) as data:
        if data["revisions"].get(revision) not in ("approved", "published"):
            raise LabError(f"Export requires an approved or published revision. Check {revision!r}.")
        destination.mkdir(mode=0o700)
        try:
            copy_site(root / revision, destination)
        except BaseException:
            shutil.rmtree(destination)
            raise


def site_file(root, parts):
    with ExitStack() as scope:
        directory = os.open(root, DIRECTORY_FLAGS)
        scope.callback(os.close, directory)
        for name in parts[:-1]:
            directory = os.open(name, DIRECTORY_FLAGS, dir_fd=directory)
            scope.callback(os.close, directory)
        return read_file(directory, parts[-1])


class StaticHandler(BaseHTTPRequestHandler):
    def serve_file(self, include_body):
        if self.headers.get_all("Host") != [f"{HOST}:{self.server.server_port}"]:
            self.send_error(400, "Use the printed loopback address.")
            return
        try:
            target = urlsplit(self.path)
            path = unquote(target.path, errors="strict")
        except (ValueError, UnicodeError):
            self.send_error(400, "Invalid path.")
            return
        if target.netloc or target.scheme or not path.startswith("/"):
            self.send_error(400, "Invalid path.")
            return
        if path.endswith("/"):
            path += "index.html"
        parts = path[1:].split("/")
        suffix = Path(parts[-1]).suffix.lower()
        if len(parts) > DEPTH_LIMIT + 1 or suffix not in TYPES or not all(NAME.fullmatch(p) for p in parts):
            self.send_error(404)
            return
        try:
            content = site_file(self.server.site(), parts)
        except (LabError, OSError):
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", TYPES[suffix])
        self.send_header("Content-Length", str(len(content)))
        origin = f"http://{HOST}:{self.server.server_port}"
        self.send_header("Content-Security-Policy", CSP.format(origin=origin))
        self.send_header("X-Content-Type-Options", "nosniff")
        if suffix == ".html":
            self.send_header("Cross-Origin-Resource-Policy", "same-origin")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        if include_body:
            self.wfile.write(content)

    def do_GET(self):
        self.serve_file(include_body=True)

    def do_HEAD(self):
        self.serve_file(include_body=False)

    def setup(self):
        self.request.settimeout(5)
        super().setup()


def stop_server(_signal, _frame):
    raise KeyboardInterrupt


def run_server(site, port):
    with HTTPServer((HOST, port), StaticHandler) as server:
        server.site = site
        print(f"http://{HOST}:{server.server_port}/", flush=True)
        server.serve_forever()


def preview(root, revision, port):
    def require_previewable():
        with catalog(root) as data:
            if data["revisions"].get(revision) not in ("pending", "approved", "published"):
                raise LabError(f"No preview is available for {revision!r}.")

    require_previewable()
    with tempfile.TemporaryDirectory(dir=root, prefix=".preview-") as scratch:
        site = Path(scratch)
        copy_site(root / revision, site)

        def preview_site():
            require_previewable()
            return site

        run_server(preview_site, port)


def serve(root, port):
    def current_site():
        with catalog(root) as data:
            if data["current"] is None:
                raise LabError("Publish an approved revision before serving.")
            return root / data["current"]

    current_site()
    run_server(current_site, port)


def parse_revision(raw):
    if not REVISION.fullmatch(raw):
        raise argparse.ArgumentTypeError("Use 1–40 lowercase letters, digits, or hyphens, starting with a letter or digit.")
    return raw


def parse_port(raw):
    try:
        port = int(raw)
    except ValueError as error:
        raise argparse.ArgumentTypeError("Use a port between 0 and 65535.") from error
    if not 0 <= port <= 65535:
        raise argparse.ArgumentTypeError("Use a port between 0 and 65535.")
    return port


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state", required=True, type=Path, help="dedicated owner-only demo directory")
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("submit", "preview", "approve", "reject", "publish", "rollback", "export"):
        command = commands.add_parser(name)
        command.add_argument("revision", type=parse_revision)
        if name == "submit":
            command.add_argument("source", type=Path)
        if name == "preview":
            command.add_argument("--port", type=parse_port, default=8000)
        if name == "export":
            command.add_argument("destination", type=Path)
    commands.add_parser("serve").add_argument("--port", type=parse_port, default=8080)
    args = parser.parse_args()
    root = args.state.absolute()
    serving = args.command in {"serve", "preview"}
    if serving:
        signal.signal(signal.SIGTERM, stop_server)
    try:
        if args.command == "submit":
            submit(root, args.revision, args.source)
        elif args.command == "preview":
            preview(root, args.revision, args.port)
        elif args.command == "serve":
            serve(root, args.port)
        elif args.command == "export":
            export(root, args.revision, args.destination)
        else:
            set_release(root, args.revision, args.command)
    except (LabError, OSError) as error:
        print(f"lab-publish: {error}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 0 if serving else 130
    if not serving:
        print(f"{args.command}: {args.revision}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
