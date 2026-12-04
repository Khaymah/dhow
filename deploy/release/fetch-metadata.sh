#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 || -z "$1" || -z "$2" ]]; then
  printf 'usage: %s OWNER/REPOSITORY DESTINATION\n' "$0" >&2
  exit 2
fi

repository=$1
destination=$2
if [[ ! "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
  printf 'fetch-metadata.sh: %s is not OWNER/REPOSITORY\n' "$repository" >&2
  exit 2
fi
url="https://github.com/${repository}.git"

status=0
git ls-remote --exit-code --heads "$url" tuf-metadata > /dev/null || status=$?
case "$status" in
  0)
    git clone --quiet --depth 1 --branch tuf-metadata "$url" "$destination"
    echo "exists=true"
    ;;
  2)
    echo "::warning::the tuf-metadata branch does not exist yet" >&2
    echo "exists=false"
    ;;
  *)
    echo "::error::could not list the branches of $repository (exit code $status)" >&2
    exit 1
    ;;
esac
