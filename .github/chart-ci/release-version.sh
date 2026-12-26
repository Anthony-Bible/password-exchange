#!/usr/bin/env bash
# Prints the chart version for a release tag (vX.Y.Z[-pre] -> X.Y.Z[-pre]).
# Fails on anything else. Build metadata is refused: the images have no such tag.
set -euo pipefail

tag="${1:?usage: release-version.sh <tag>}"
num='(0|[1-9][0-9]*)'
id='(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)'
if [[ ! "${tag}" =~ ^v${num}\.${num}\.${num}(-${id}(\.${id})*)?$ ]]; then
  echo "::error::tag '${tag}' is not vX.Y.Z or vX.Y.Z-prerelease" >&2
  exit 1
fi
echo "${tag#v}"
