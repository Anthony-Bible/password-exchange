#!/usr/bin/env bash
# Waits until ci.yml has published every public image of a release. Run it without
# a registry login, so it also proves the images can be pulled anonymously.
set -euo pipefail

version="${1:?usage: wait-for-images.sh <version>}"
deadline=$((SECONDS + ${WAIT_SECONDS:-2700}))
for name in password-exchange password-exchange-slackbot password-exchange-e2e password-exchange-e2e-firefox; do
  image="ghcr.io/anthony-bible/${name}:${version}"
  until docker buildx imagetools inspect "${image}" >/dev/null 2>&1; do
    if ((SECONDS >= deadline)); then
      echo "::error::timed out waiting for ${image} (see the CI workflow run for this tag)"
      exit 1
    fi
    echo "waiting for ${image}"
    sleep 30
  done
  echo "found ${image}"
done
