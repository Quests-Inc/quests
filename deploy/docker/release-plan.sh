#!/usr/bin/env bash
# Which release images can be reused from the previous release instead of being rebuilt.
#
#   release-plan.sh VERSION [REF]        REF defaults to HEAD (the commit being released)
#
# Prints key=value lines (usable as $GITHUB_OUTPUT):
#   prev=0.2.10            the previous final release (the newest vX.Y.Z tag that is an ancestor of REF), empty if none
#   unchanged=bot          images whose inputs did not change since `prev` (space-separated; may be empty)
#   python_changed=true    the api-python base block changed (or there is no previous release) → rebuild and push it
#   pybase=py-1a2b3c4d     tag for the api-python image built from REF
#   pybase_prev=py-9f8e7d6c  the previous release's api-python tag (empty when none); reuse it when !python_changed
#
# An image listed in `unchanged` is published under the new version by re-tagging the previous release's image
# (same manifest, same layers), so the server finds every layer already on disk and pulls nothing.
#
# `api` is never listed: its binary carries the release version (`quests-server version`, /api/health).
# The api-python image is the opposite concern: it is rebuilt only when its own block in the Dockerfile
# changes (quest=630) — its layers then keep their digests across releases and the server stops re-pulling
# the ~1.3 GB of python/torch on every deploy.
# Any doubt (no previous release, a path that cannot be diffed) means "changed": a rebuild is always safe.
set -euo pipefail

version="${1:?usage: release-plan.sh VERSION [REF]}"
ref="${2:-HEAD}"

# What the `bot` image is built from (deploy/docker/Dockerfile: the python-base and bot stages).
bot_inputs=(
  src
  pyproject.toml
  uv.lock
  README.md
  deploy/docker/Dockerfile
  deploy/docker/entrypoint-bot.sh
  .dockerignore
)

# The hashed slice of the Dockerfile that defines the api-python base image (the >>>/<<< markers).
dockerfile_of() { git show "$1":deploy/docker/Dockerfile 2>/dev/null || true; }
python_block_hash() {
  local content
  content="$(dockerfile_of "$1" | sed -n '/^# >>> api-python/,/^# <<< api-python/p')"
  [ -n "$content" ] && printf '%s' "$content" | sha256sum | cut -c1-8 || echo ""
}

prev_tag="$(git tag --merged "$ref" --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname \
  | grep -vE -- '-' | grep -vxF "v${version}" | head -n 1 || true)"

unchanged=()
pybase_prev=""
if [ -n "$prev_tag" ]; then
  if git diff --quiet "$prev_tag" "$ref" -- "${bot_inputs[@]}"; then
    unchanged+=(bot)
  fi
  pybase_prev="$(python_block_hash "$prev_tag")"
fi
pybase="$(python_block_hash "$ref")"
python_changed=false
if [ -z "$pybase" ] || [ "$pybase" != "$pybase_prev" ]; then
  python_changed=true
fi

echo "prev=${prev_tag#v}"
echo "unchanged=${unchanged[*]:-}"
echo "python_changed=$python_changed"
echo "pybase=py-${pybase:-unknown}"
echo "pybase_prev=${pybase_prev:+py-$pybase_prev}"
