#!/usr/bin/env bash
# Refuse to release a tag that is not on main, that was moved or deleted on
# GitHub, or that is already published (docs/dev/design/m5-release.md §1).
# release.yml runs this right after the checkout, and again just before
# GoReleaser, because the tests take minutes.
#
#   scripts/release/check-tag.sh v0.1.0 kiyohara/mcp-repo-relay
#
# It needs the full history with origin/main, and a GH_TOKEN for `gh`. It only
# reads. It does not see a draft that a failed release left behind.

set -euo pipefail

tag="$1"
repo="$2"

fail() {
  echo "::error::$1"
  exit 1
}

commit="$(git rev-parse --verify "refs/tags/${tag}^{commit}")"
head="$(git rev-parse --verify HEAD)"
main="$(git rev-parse --verify refs/remotes/origin/main)"
echo "tag ${tag}: ${commit}"
echo "HEAD: ${head}"
echo "origin/main: ${main}"

if [ "${commit}" != "${head}" ]; then
  fail "the checked-out commit is not the commit of ${tag}"
fi

# The tag on GitHub now, not the one that was fetched. An annotated tag has a
# second line, "^{}", with its commit. The repository is public, so this needs
# no credential.
remote="$(git ls-remote origin "refs/tags/${tag}" "refs/tags/${tag}^{}")" ||
  fail "could not read ${tag} from GitHub"
remote_commit="$(awk -v ref="refs/tags/${tag}" '
  $2 == ref { object = $1 }
  $2 == ref "^{}" { peeled = $1 }
  END { print (peeled != "" ? peeled : object) }
' <<<"${remote}")"
echo "${tag} on GitHub: ${remote_commit:-none}"
if [ -z "${remote_commit}" ]; then
  fail "${tag} was deleted on GitHub"
fi
if [ "${remote_commit}" != "${head}" ]; then
  fail "${tag} was moved to another commit on GitHub"
fi

# 1 means "not an ancestor". Anything else is an error of git.
ancestor=0
git merge-base --is-ancestor "${commit}" "${main}" || ancestor=$?
case "${ancestor}" in
  0) echo "the commit of ${tag} is on main" ;;
  1) fail "the commit of ${tag} is not on main" ;;
  *) fail "could not compare the commit of ${tag} with main" ;;
esac

# `gh` exits with 1 for every HTTP error, so the status line decides. This
# endpoint returns only published releases.
response="$(gh api --include "repos/${repo}/releases/tags/${tag}")" || true
status_line="${response%%$'\n'*}"
if [[ "${status_line}" =~ ^HTTP/[0-9.]+\ ([0-9]{3}) ]]; then
  code="${BASH_REMATCH[1]}"
else
  code="none"
fi
case "${code}" in
  404) echo "${tag} is not published yet (HTTP 404)" ;;
  200) fail "${tag} is already published; release the next version instead" ;;
  *) fail "could not find out whether ${tag} is published (HTTP status: ${code})" ;;
esac
