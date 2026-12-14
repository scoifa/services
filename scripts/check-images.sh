#!/usr/bin/env bash
set -euo pipefail

work=$(mktemp -d)
status="scoifa-status-test-${work##*.}"
project="scoifa-project-test-${work##*.}"
cleanup() {
  docker rm -f "$status" "$project" >/dev/null 2>&1 || true
  rm -rf -- "$work"
}
trap cleanup EXIT

go build -o "$work/lab-publish" ./cmd/lab-publish
publisher() { "$work/lab-publish" --state "$work/state" "$@"; }
publisher submit trees-v1 samples/campus-tree-guide
publisher approve trees-v1
sha=$(publisher bundle trees-v1 "$work/bundle")

for arch in amd64 arm64; do
  docker buildx build --platform "linux/$arch" --load -t "scoifa-status:ci-$arch" status-service
  docker buildx build --platform "linux/$arch" --load -f hosting/Dockerfile \
    --build-context "bundle=$work/bundle" --build-arg "BUNDLE_SHA256=$sha" \
    -t "scoifa-site:ci-$arch" .
  for image in scoifa-status scoifa-site; do
    test "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image:ci-$arch")" = "linux/$arch"
    test "$(docker image inspect --format '{{.Config.User}}' "$image:ci-$arch")" = '65532:65532'
  done
  test "$(docker image inspect --format '{{index .Config.Labels "org.scoifa.bundle.sha256"}}' "scoifa-site:ci-$arch")" = "$sha"
done

poll() {
  local origin=$1 path=$2
  curl --fail --silent --show-error --retry 20 --retry-connrefused \
    --retry-delay 1 --max-time 3 --retry-max-time 25 "$origin$path"
}
run_private() {
  local name=$1 image=$2
  shift 2
  docker run --detach --name "$name" --read-only --cap-drop ALL \
    --security-opt no-new-privileges --publish 127.0.0.1::8080 "$image" "$@" >/dev/null
  printf 'http://%s\n' "$(docker port "$name" 8080/tcp)"
}
status_origin=$(run_private "$status" scoifa-status:ci-amd64 -listen=:8080)
test "$(poll "$status_origin" /healthz)" = 'ok'
test "$(poll "$status_origin" /readyz)" = 'ready'
test "$(poll "$status_origin" /status)" = '{"release":"dev"}'

project_origin=$(run_private "$project" scoifa-site:ci-amd64)
test "$(poll "$project_origin" /healthz)" = 'ok'
test "$(poll "$project_origin" /readyz)" = 'ready'
poll "$project_origin" / > "$work/index.html"
poll "$project_origin" /style.css > "$work/style.css"
cmp "$work/index.html" samples/campus-tree-guide/index.html
cmp "$work/style.css" samples/campus-tree-guide/style.css
test "$(curl -fsSI "$project_origin/" | tr -d '\r' | sed -n 's/^X-Scoifa-Bundle-Sha256: //p')" = "$sha"

for name in "$status" "$project"; do
  docker stop --time 8 "$name" >/dev/null
  test "$(docker inspect --format '{{.State.ExitCode}}' "$name")" = 0
done

printf '\nchanged after approval\n' >> "$work/bundle/site/style.css"
if docker buildx build --platform linux/amd64 --target build -f hosting/Dockerfile \
  --build-context "bundle=$work/bundle" --build-arg "BUNDLE_SHA256=$sha" . > "$work/rejected.log" 2>&1; then
  echo 'The image build accepted changed content' >&2
  exit 1
fi
if ! grep -q 'bundle site files do not match the approved manifest' "$work/rejected.log"; then
  cat "$work/rejected.log" >&2
  exit 1
fi
