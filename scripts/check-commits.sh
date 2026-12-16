#!/usr/bin/env bash
#
# Validate Conventional Commits messages — the convention that drives
# automated releases via semantic-release. See docs/RELEASING.md.
#
# Usage:
#   bash scripts/check-commits.sh <before-sha> <after-sha>   # every commit in a push range
#   bash scripts/check-commits.sh --title "<title>"          # a pull request title
#
# A <before-sha> of all zeros (new branch or force-push) is handled by
# validating only the head commit.

set -euo pipefail

# Conventional Commits 1.0.0: type(scope)!: description
# Types: the spec's own (feat, fix, perf, revert) plus the common recommended set.
readonly PATTERN='^(feat|fix|perf|revert|build|chore|ci|docs|refactor|style|test)(\([^)]+\))?!?: .+'

fail() {
  echo "error: $1" >&2
  exit 1
}

check_subject() {
  local subject="$1"

  # Ignore git-generated merge and revert messages.
  case "$subject" in
    "Merge "* | "Revert "*) return 0 ;;
  esac

  if [[ ! "$subject" =~ $PATTERN ]]; then
    fail "\"$subject\" is not a conventional commit subject.
Expected format: <type>(<optional scope>)!<optional space>: <description>
  types: feat, fix, perf, revert, build, chore, ci, docs, refactor, style, test
  examples: feat: add per-step timeouts
            fix(controller): drop events after the run loop exits
            docs: document Handle.Events
See docs/RELEASING.md for how types map to version bumps."
  fi

  echo "ok: $subject"
}

main() {
  case "${1:-}" in
    --title)
      [[ $# -eq 2 ]] || fail "usage: check-commits.sh --title <title>"
      check_subject "$2"
      ;;
    "")
      fail "usage: check-commits.sh <before-sha> <after-sha> | --title <title>"
      ;;
    *)
      [[ $# -eq 2 ]] || fail "usage: check-commits.sh <before-sha> <after-sha> | --title <title>"
      local before="$1" after="$2"
      if [[ "$before" =~ ^0+$ ]]; then
        # New branch or force-push: no usable range; check the head commit.
        check_subject "$(git log -1 --format=%s "$after")"
      else
        local subject
        while IFS= read -r subject; do
          check_subject "$subject"
        done < <(git log --format=%s "${before}..${after}")
      fi
      ;;
  esac
}

main "$@"