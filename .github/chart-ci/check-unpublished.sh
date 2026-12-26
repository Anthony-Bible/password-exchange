#!/usr/bin/env bash
# Fails unless the chart version is definitely absent from GHCR: released versions
# are immutable, but GHCR tags are not. Authenticated, because a new package is
# private and would look absent to an anonymous request.
set -euo pipefail

version="${1:?usage: check-unpublished.sh <version>}"
: "${GITHUB_ACTOR:?}" "${GITHUB_TOKEN:?}"
repo=anthony-bible/charts/password-exchange

# Credentials go to curl on stdin (-K -), not in its arguments.
token=$(printf 'user = "%s:%s"\n' "${GITHUB_ACTOR}" "${GITHUB_TOKEN}" |
  curl -fsS -K - "https://ghcr.io/token?service=ghcr.io&scope=repository:${repo}:pull" | jq -er .token)
status=$(printf 'header = "Authorization: Bearer %s"\n' "${token}" |
  curl -sS -K - -o /dev/null -w '%{http_code}' \
  -H 'Accept: application/vnd.oci.image.manifest.v1+json' \
  "https://ghcr.io/v2/${repo}/manifests/${version}")
case "${status}" in
  404) echo "${version} is not published yet" ;;
  200)
    echo "::error::chart ${version} is already published; released versions are never overwritten"
    exit 1
    ;;
  *)
    echo "::error::cannot tell whether chart ${version} exists (HTTP ${status})"
    exit 1
    ;;
esac
