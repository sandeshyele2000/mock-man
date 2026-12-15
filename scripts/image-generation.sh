#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || -z "${1:-}" ]]; then
  printf 'Usage: bash %s <version>\nExample: bash %s 1.0.2\n' "${0##*/}" "${0##*/}" >&2
  exit 1
fi

PROJECT_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="$1"
GIT_TAG="v${VERSION#v}"
PLATFORMS="${PLATFORMS:-linux/amd64,linux/arm64}"

if [[ ! "$VERSION" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]]; then
  printf 'Invalid Docker image version: %s\n' "$VERSION" >&2
  exit 1
fi
if ! git check-ref-format "refs/tags/$GIT_TAG"; then
  printf 'Version produces an invalid Git tag: %s\n' "$GIT_TAG" >&2
  exit 1
fi

require_clean_checkout() {
  if [[ -n "$(git -C "$PROJECT_ROOT" status --porcelain)" ]]; then
    printf 'Commit or stash your changes before publishing a release.\n' >&2
    exit 1
  fi
}

require_clean_checkout
COMMIT="$(git -C "$PROJECT_ROOT" rev-parse HEAD)"

if git -C "$PROJECT_ROOT" show-ref --verify --quiet "refs/tags/$GIT_TAG"; then
  printf 'Git tag %s already exists locally; choose a new release version.\n' "$GIT_TAG" >&2
  exit 1
fi
REMOTE_TAG="$(git -C "$PROJECT_ROOT" ls-remote --tags origin "refs/tags/$GIT_TAG")"
if [[ -n "$REMOTE_TAG" ]]; then
  printf 'Git tag %s already exists on origin; choose a new release version.\n' "$GIT_TAG" >&2
  exit 1
fi

printf 'Building and pushing Mockman version %s for %s\n' "$VERSION" "$PLATFORMS"

docker buildx build \
  --platform "$PLATFORMS" \
  -f "$PROJECT_ROOT/backend/Dockerfile" \
  --label org.opencontainers.image.source=https://github.com/sandeshyele2000/mock-man \
  -t "ghcr.io/sandeshyele2000/mockman-backend:${VERSION}" \
  --push "$PROJECT_ROOT"

docker buildx build \
  --platform "$PLATFORMS" \
  -f "$PROJECT_ROOT/frontend/Dockerfile" \
  --label org.opencontainers.image.source=https://github.com/sandeshyele2000/mock-man \
  -t "ghcr.io/sandeshyele2000/mockman-dashboard:${VERSION}" \
  --push "$PROJECT_ROOT"

printf 'Successfully pushed both images with version %s\n' "$VERSION"

require_clean_checkout
if [[ "$(git -C "$PROJECT_ROOT" rev-parse HEAD)" != "$COMMIT" ]]; then
  printf 'HEAD changed during the build; refusing to tag a different commit.\n' >&2
  exit 1
fi

git -C "$PROJECT_ROOT" tag -a "$GIT_TAG" "$COMMIT" -m "Mockman ${VERSION#v}"
if ! git -C "$PROJECT_ROOT" push origin "refs/tags/$GIT_TAG"; then
  printf 'Images and local tag were created, but the tag push failed. Retry: git push origin refs/tags/%s\n' "$GIT_TAG" >&2
  exit 1
fi
printf 'Successfully created and pushed Git tag %s\n' "$GIT_TAG"
