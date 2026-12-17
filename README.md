# SCOIFA Services

Experimental open-source computing services and applications for students.
This repository is for [SCOIFA](https://github.com/scoifa) service proposals,
local prototypes, reusable student utilities and feasibility experiments.
NixOS hosts live in [scoifa/infra](https://github.com/scoifa/infra), and
Kubernetes workloads live in [scoifa/cluster](https://github.com/scoifa/cluster).

Start with a student task and the tools already available to solve it. Use a
small written proposal or a local experiment to test what still needs work.
The [society publishing pilot](https://github.com/scoifa/.github/blob/HEAD/docs/service-pilot.md)
is an example of defining a need and planning how to test it. The experiments
in this repository are candidates for review and carry no hosting commitment.

Browse [service research and prototype issues](https://github.com/scoifa/services/issues)
and read the [contribution guide](CONTRIBUTING.md).
Use the [pilot readiness checklist](docs/pilot-readiness.md) when reviewing
whether an experiment is ready for real users.
See the [student tool comparison](docs/student-tool-alternatives.md) and
[notebook options](docs/notebook-options.md) for self-service starting points.
The [availability experiment](experiments/availability/README.md) compares a
status notice with a service list using synthetic data on loopback.

## Try the static publishing prototype

Use Linux or WSL with the Go release in [go.mod](go.mod). From a clone of
`services` beside the `infra` checkout, use `nix develop ../infra#node-kit`
to enter the pinned Go shell. The CLI uses the Go standard library.

From the `services` directory, create a private demo workspace. Use a Linux
temporary directory on WSL and keep this shell open for the exercise.

```sh
demo=$(mktemp -d)
go build -o "$demo/lab-publish" ./cmd/lab-publish
lab() { "$demo/lab-publish" --state "$demo/state" "$@"; }

lab submit v1 samples/campus-tree-guide
lab preview v1 --port 0
```

Open the printed loopback URL and check the Campus Tree Guide heading and
styling. Stop the preview with Ctrl+C. Then approve the revision, publish
it and check the same heading at the new loopback URL.

```sh
lab approve v1
lab publish v1
lab serve --port 0
```

Stop serving with Ctrl+C. Try rejecting a sample revision, then approve and
publish a revised heading under a new revision name. A rejected name stays
rejected. Both revisions below use the same test copy.

```sh
cp -r samples/campus-tree-guide "$demo/edit"
sed -i 's/Campus Tree Guide/Tree Guide Field Notes/g' "$demo/edit/index.html"
lab submit declined "$demo/edit"
lab reject declined
lab serve --port 0
```

The served heading is still **Campus Tree Guide**. Stop the server, publish
the new revision, and check the heading is **Tree Guide Field Notes**.

```sh
lab submit v2 "$demo/edit"
lab approve v2
lab publish v2
lab serve --port 0
```

Stop the server again. Switch back to the earlier release and export its
original files to a new directory outside the publishing state.

```sh
lab rollback v1
lab export v1 "$demo/export"
diff -r samples/campus-tree-guide "$demo/export"
lab serve --port 0
```

The heading returns to **Campus Tree Guide** and `diff` prints nothing.
Stop the server. `lab preview` also removes its temporary copy on
normal shutdown, Ctrl+C, or SIGTERM. `--port 0` lets Linux choose a free port.

```sh
go vet ./...
go test -race ./...
```

The [pull request workflow](.github/workflows/check.yml) runs the same
tests for intake, approval and rejection, loopback requests, interrupted
submissions and exports, file integrity, rollback, and listener cleanup. The server
reads the current approved revision per request, so it can also stay up
through changes made from a second shell using the same `--state` directory.
To use an existing workspace created by the Python CLI, pass its directory
with `--state`. The Go CLI reads the existing catalog and snapshots directly.

## Build an approved project image

Use the synthetic site and a revision approved in the preceding
exercise. Run these commands before removing the `demo` workspace. Docker
Buildx builds the image for the local architecture unless you set `--platform`.

```sh
sha=$(lab bundle v1 "$demo/trees-v1")
image="scoifa-site:sha-$sha"
docker buildx build --load -f hosting/Dockerfile --build-context bundle="$demo/trees-v1" \
  --build-arg BUNDLE_SHA256="$sha" --tag "$image" .
```

The bundle contains the approved static files and a manifest of their hashes.
The CLI prints the manifest SHA-256, which the image verifies during the
build and before serving. The seal covers the project revision and complete
set of file contents. Empty directories are omitted so the directory tree
follows the approved file paths. Use the same hash for repeat builds of one
revision and a new revision name when publishing a change. Legacy records
without hashes need a new submission and approval before bundling.

The project container serves port 8080 with `/healthz` and `/readyz`. Its
static responses include `X-Scoifa-Revision` and `X-Scoifa-Bundle-Sha256`.
The publisher prepares the verified build input. Deployment and rollback
are operator actions documented in [scoifa/cluster](https://github.com/scoifa/cluster).
After the exercise, remove the temporary workspace when you no longer need
the exports or bundles.

```sh
test -n "$demo" && rm -r -- "$demo"
```

The [status service](status-service) supplies `/healthz`, `/readyz`, and
`/status` and also listens on port 8080. Build its image with
`docker build -t scoifa-status:dev status-service`. The cluster deployment
supplies `-listen=:8080` for access on the private pod network.

The status source and tests came from the original [infra status service
commit](https://github.com/scoifa/infra/commit/7184f9aa1c15b77cdcf80d65ebd8c8668fb031cd)
by Woeter, under the same [MIT license](LICENSE). The original infra
rehearsal remains available during migration.

Run `bash scripts/check-images.sh` on an AMD64 Linux Docker host to build
both architectures and check native health, exact content, tamper rejection,
and SIGTERM shutdown using loopback listeners.

### Boundaries and decision

This is a single-operator demo using synthetic files. A submission is a
directory with a nonempty `index.html` at its root. It supports UTF-8 HTML,
CSS and plain text, plus PNG, JPEG, GIF and WebP. The CLI rejects hidden or
unsafe paths, links, special files, oversized trees and overwriting known
revisions or exports. The publisher serves only loopback requests to its
printed address and applies a browser sandbox that blocks submitted scripts
and forms. Keep the trusted operator’s state private. Preview and publication
do not implement accounts, authorization, or network isolation from other
processes on your computer. Keep sample content and external links under your
control. If you reject a revision while its preview is running, the server
stops serving the files on new requests. New snapshots record file hashes at
submission. Older revisions gain hashes on their next approval, publication,
or rollback. The catalog and snapshots belong to the trusted operator.

Stop the listener before leaving the exercise. If a process stops abruptly
while copying a submission or export, retry the command. Temporary data can
remain in the demo workspace. If an export stops during the final directory
rename, retry using an unused destination. Use a disposable workspace and
keep anything valuable elsewhere.

The [self-service Pages guide](https://scoifa.github.io/website/publish/)
lets an editor make and recover a change in the repository they already own.
In this local exercise a submission adds an approval and a publication step
for the operator. It let us preview a change and reject it while the local
release pointer continued to serve the original site. It also recovered and
exported the known-good source. Those checks support a review experiment when
a group specifically needs a separate publisher. They do not establish
demand or justify replacing the self-service guide. A shared or public
service, or accepting submissions from students, would require approval and
a separate security review. The isolated NixOS VM in `infra` provides a
different boundary for infrastructure exercises, with a guest filesystem and
no network card.

The [rehearsal record](docs/publishing-rehearsal.md) captures the tested
workflow and the [export exercise](docs/portable-export.md) covers handing
the source back to its owner.
