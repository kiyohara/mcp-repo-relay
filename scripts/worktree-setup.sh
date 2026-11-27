#!/usr/bin/env bash
# Copy gitignored local files into a linked git worktree (README §14.2).
#
#   scripts/worktree-setup.sh [--source <dir>] [--dest <dir>] [--force] [--dry-run]
#
# A new git worktree contains the tracked files only. Local files such as
# .claude/settings.local.json are gitignored, so a session that works in the
# worktree loses them (for Claude Code: the extra directories and the deny
# rules). This script copies the files listed in .worktreeinclude from the
# main worktree into the current worktree.
#
# Safety:
#   - Only the files listed in .worktreeinclude are handled, never everything
#     in .gitignore. That list must not name files with raw secrets.
#   - File contents are never printed; only paths and actions are.
#   - Existing files are kept unless --force is given.
#   - Nothing is written through a symbolic link: a destination that is a
#     symlink, or that would end up outside the destination directory because
#     a parent directory is a symlink, is refused (also with --force).
#
# Exit status: 0 if every listed file is in place, 1 if a listed file is
# missing in the source or a destination was refused (the session would then
# work without those local settings), 2 on a usage or allowlist error.
# Compatible with the bash 3.2 that ships with macOS.

set -euo pipefail

self="worktree-setup"

usage() {
  cat <<'EOF'
usage: worktree-setup.sh [--source <dir>] [--dest <dir>] [--force] [--dry-run]

Copies the gitignored local files listed in .worktreeinclude from the main
worktree into the current git worktree.

options:
  --source <dir>  copy from this directory (default: the main worktree)
  --dest <dir>    copy into this directory (default: the current worktree)
  --force         overwrite files that already exist in the destination
  --dry-run       print what would be done without copying anything
  -h, --help      show this help
EOF
}

force=0
dry_run=0
source_dir=""
dest_dir=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    --source)
      [ "$#" -ge 2 ] || { echo "${self}: --source needs a path" >&2; exit 2; }
      source_dir="$2"; shift 2 ;;
    --source=*) source_dir="${1#--source=}"; shift ;;
    --dest)
      [ "$#" -ge 2 ] || { echo "${self}: --dest needs a path" >&2; exit 2; }
      dest_dir="$2"; shift 2 ;;
    --dest=*) dest_dir="${1#--dest=}"; shift ;;
    --force) force=1; shift ;;
    --dry-run) dry_run=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "${self}: unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

# Destination: the root of the current worktree.
if [ -z "${dest_dir}" ]; then
  if ! dest_dir="$(git rev-parse --show-toplevel 2>/dev/null)"; then
    echo "${self}: run this inside a git worktree, or pass --dest" >&2
    exit 2
  fi
fi

# Source: the main worktree. In a linked worktree --git-common-dir points at
# the .git directory of the main worktree; its parent is the main worktree.
if [ -z "${source_dir}" ]; then
  if ! common_git_dir="$(git -C "${dest_dir}" rev-parse --git-common-dir 2>/dev/null)"; then
    echo "${self}: cannot find the main worktree of ${dest_dir}; pass --source" >&2
    exit 2
  fi
  case "${common_git_dir}" in
    /*) ;;
    *) common_git_dir="${dest_dir}/${common_git_dir}" ;;
  esac
  source_dir="$(cd "$(dirname "${common_git_dir}")" && pwd)"
fi

for dir in "${source_dir}" "${dest_dir}"; do
  if [ ! -d "${dir}" ]; then
    echo "${self}: not a directory: ${dir}" >&2
    exit 2
  fi
done

include_file="${dest_dir}/.worktreeinclude"
if [ ! -f "${include_file}" ]; then
  echo "${self}: allowlist not found: ${include_file}" >&2
  exit 2
fi

dest_phys="$(cd "${dest_dir}" && pwd -P)"

copied=0
skipped=0
missing=0
refused=0

while IFS= read -r raw || [ -n "${raw}" ]; do
  line="${raw%%#*}"
  # Trim leading and trailing whitespace.
  line="${line#"${line%%[![:space:]]*}"}"
  line="${line%"${line##*[![:space:]]}"}"
  [ -n "${line}" ] || continue

  # The allowlist is a safety boundary: only paths below the repository root.
  case "${line}" in
    /*|..|../*|*/../*|*/..)
      echo "${self}: rejected allowlist entry (must be relative, without '..'): ${line}" >&2
      exit 2 ;;
  esac

  src="${source_dir}/${line}"
  dst="${dest_dir}/${line}"

  if [ ! -f "${src}" ]; then
    echo "${self}: missing in source, skipped: ${line}" >&2
    missing=$((missing + 1))
    continue
  fi

  if [ "${src}" -ef "${dst}" ]; then
    # Source and destination are the same file (run in the main worktree).
    echo "${self}: already in place: ${line}"
    skipped=$((skipped + 1))
    continue
  fi

  # Never write through a symlink. Check the destination itself and the
  # nearest existing parent directory (a symlinked parent could lead outside).
  if [ -L "${dst}" ]; then
    echo "${self}: destination is a symbolic link, refused: ${line}" >&2
    refused=$((refused + 1))
    continue
  fi
  parent="$(dirname "${dst}")"
  while [ ! -d "${parent}" ]; do
    parent="$(dirname "${parent}")"
  done
  parent_phys="$(cd "${parent}" && pwd -P)"
  case "${parent_phys}/" in
    "${dest_phys}/"*) ;;
    *)
      echo "${self}: destination resolves outside the destination directory, refused: ${line}" >&2
      refused=$((refused + 1))
      continue ;;
  esac

  if [ -e "${dst}" ] && [ "${force}" -ne 1 ]; then
    echo "${self}: exists, kept (use --force to overwrite): ${line}"
    skipped=$((skipped + 1))
    continue
  fi

  if [ "${dry_run}" -eq 1 ]; then
    echo "${self}: would copy: ${line}"
  else
    mkdir -p "$(dirname "${dst}")"
    cp -p "${src}" "${dst}"
    echo "${self}: copied: ${line}"
  fi
  copied=$((copied + 1))
done < "${include_file}"

if [ "${dry_run}" -eq 1 ]; then
  echo "${self}: dry run, nothing was copied (would copy=${copied} skipped=${skipped} missing=${missing} refused=${refused})"
else
  echo "${self}: done (copied=${copied} skipped=${skipped} missing=${missing} refused=${refused})"
fi
echo "${self}:   source=${source_dir}"
echo "${self}:   dest=${dest_dir}"

if [ "${missing}" -gt 0 ] || [ "${refused}" -gt 0 ]; then
  echo "${self}: some local files are not in place; this worktree would run without them" >&2
  exit 1
fi
