#!/usr/bin/env bash
# Copyright 2026 Keystone Labs ApS
# SPDX-License-Identifier: Apache-2.0
#
# Checks that .github/workflows/release.yml runs before it publishes a release.
# Each command prints a reason and exits non-zero when the release must stop.
#
# Usage:
#   packaging/release/check.sh version <tag>
#   packaging/release/check.sh notes <tag> <CHANGELOG.md>
#   packaging/release/check.sh on-main <commit> [<main ref>]
#   packaging/release/check.sh unreleased <tag> new|pushed [<commit>]
#   packaging/release/check.sh ci <commit>
#   packaging/release/check.sh tag-at <tag> <commit>
#
# version   the tag is vMAJOR.MINOR.PATCH, optionally -alpha.N, -beta.N or -rc.N.
# notes     prints the CHANGELOG section of the tag, without its heading.
# on-main   the commit is on the main branch (default ref origin/main).
# unreleased  no GitHub Release has the tag as its tag or name. With "new",
#           the tag must not exist on the remote either, unless it points at
#           <commit>: then an earlier run created it and failed to publish.
# ci        the newest CI run for a push of the commit to main succeeded.
#           It waits while that run is queued or running, up to
#           CI_WAIT_SECONDS (default 1800), and asks every CI_POLL_SECONDS
#           (default 30).
# tag-at    the tag on the remote points at the commit.
#
# unreleased and ci call gh, which needs GH_TOKEN and GH_REPO.

set -euo pipefail

VERSION_RE='^v[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$'
SHA_RE='^[0-9a-f]{40}$'

fail() {
  echo "::error::$*" >&2
  exit 1
}

usage() {
  sed -n '8,14p' "$0" | sed 's/^# *//' >&2
  exit 2
}

check_version() {
  [[ "$1" =~ $VERSION_RE ]] ||
    fail "version '$1' is not vMAJOR.MINOR.PATCH with an optional -alpha.N, -beta.N or -rc.N"
}

check_sha() {
  [[ "$1" =~ $SHA_RE ]] || fail "commit '$1' is not a full 40-character SHA"
}

# notes prints the lines under "## <tag>" up to the next "## " heading, with
# leading and trailing blank lines removed. The heading is "## <tag>" alone or
# followed by a space, as in "## v0.1.0-alpha.8 (2026-12-18)".
notes() {
  local tag=$1 changelog=$2 status=0
  check_version "$tag"
  [ -f "$changelog" ] || fail "$changelog not found"
  awk -v head="## ${tag}" '
    { sub(/\r$/, "") }
    found && /^## / { exit }
    found { lines[++n] = $0; next }
    $0 == head || index($0, head " ") == 1 { found = 1 }
    END {
      if (!found) exit 3
      first = 1
      while (first <= n && lines[first] ~ /^[[:space:]]*$/) first++
      last = n
      while (last >= first && lines[last] ~ /^[[:space:]]*$/) last--
      if (first > last) exit 4
      for (i = first; i <= last; i++) print lines[i]
    }
  ' "$changelog" || status=$?
  case "$status" in
    0) ;;
    3) fail "$changelog has no '## ${tag}' heading" ;;
    4) fail "the '## ${tag}' section of $changelog is empty" ;;
    *) fail "could not read $changelog" ;;
  esac
}

on_main() {
  local sha=$1 ref=${2:-origin/main}
  check_sha "$sha"
  git rev-parse --verify --quiet "${ref}^{commit}" >/dev/null || fail "$ref not found; fetch the full history"
  git merge-base --is-ancestor "$sha" "$ref" || fail "commit $sha is not on $ref"
}

unreleased() {
  local tag=$1 mode=$2 sha=${3:-} target names
  check_version "$tag"
  [ -z "$sha" ] || check_sha "$sha"
  case "$mode" in
    new)
      target=$(remote_tag_target "$tag")
      if [ -n "$target" ]; then
        [ -n "$sha" ] && [ "$target" = "$sha" ] ||
          fail "tag $tag already exists on the remote"
        echo "tag $tag exists at $sha already, so it is published as it is"
      fi
      ;;
    pushed) ;;
    *) usage ;;
  esac
  : "${GH_REPO:?GH_REPO must name the repository}"
  names=$(gh api --paginate "repos/${GH_REPO}/releases?per_page=100" --jq '.[] | .tag_name, .name')
  # Not through a pipe: grep -q stops at the first match, and with pipefail a printf that is
  # still writing then turns the match into none.
  if grep -Fxq -- "$tag" <<<"$names"; then
    fail "a GitHub Release named $tag already exists"
  fi
}

# remote_tag_target prints the commit the tag on the remote points at, or
# nothing when the tag does not exist. An annotated tag is followed to its
# commit.
remote_tag_target() {
  local tag=$1 refs target
  refs=$(git ls-remote origin "refs/tags/${tag}" "refs/tags/${tag}^{}") ||
    fail "could not list the tags on the remote"
  target=$(printf '%s\n' "$refs" | awk -v ref="refs/tags/${tag}^{}" '$2 == ref { print $1 }')
  if [ -z "$target" ]; then
    target=$(printf '%s\n' "$refs" | awk -v ref="refs/tags/${tag}" '$2 == ref { print $1 }')
  fi
  printf '%s' "$target"
}

# tag_at checks that the tag on the remote points at the commit.
tag_at() {
  local tag=$1 sha=$2 target
  check_version "$tag"
  check_sha "$sha"
  target=$(remote_tag_target "$tag")
  [ -n "$target" ] || fail "tag $tag does not exist on the remote"
  [ "$target" = "$sha" ] || fail "tag $tag points at $target, not at the checked commit $sha"
  echo "tag $tag points at $sha"
}

ci() {
  local sha=$1 deadline run status conclusion url
  check_sha "$sha"
  : "${GH_REPO:?GH_REPO must name the repository}"
  deadline=$(($(date +%s) + ${CI_WAIT_SECONDS:-1800}))
  while :; do
    run=$(gh api "repos/${GH_REPO}/actions/workflows/ci.yml/runs?head_sha=${sha}&event=push&branch=main&per_page=1" \
      --jq '(.workflow_runs[0] // {}) | [.status // "none", .conclusion // "none", .html_url // "-"] | join(" ")')
    read -r status conclusion url <<<"$run"
    case "$status" in
      none) fail "CI has no run for a push of $sha to main" ;;
      completed)
        [ "$conclusion" = success ] || fail "CI for $sha ended with $conclusion: $url"
        echo "CI for $sha passed: $url"
        return 0
        ;;
    esac
    if [ "$(date +%s)" -ge "$deadline" ]; then
      fail "CI for $sha is still $status after waiting: $url"
    fi
    echo "CI for $sha is $status; waiting: $url"
    sleep "${CI_POLL_SECONDS:-30}"
  done
}

[ "$#" -ge 1 ] || usage
command=$1
shift
case "$command" in
  version) [ "$#" -eq 1 ] || usage; check_version "$1" ;;
  notes) [ "$#" -eq 2 ] || usage; notes "$1" "$2" ;;
  on-main) [ "$#" -ge 1 ] && [ "$#" -le 2 ] || usage; on_main "$@" ;;
  unreleased) [ "$#" -eq 2 ] || [ "$#" -eq 3 ] || usage; unreleased "$@" ;;
  ci) [ "$#" -eq 1 ] || usage; ci "$1" ;;
  tag-at) [ "$#" -eq 2 ] || usage; tag_at "$1" "$2" ;;
  *) usage ;;
esac
