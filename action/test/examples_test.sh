#!/usr/bin/env bash
# Checks action/examples/*.yml: valid YAML, every `uses:` pinned by a 40-hex SHA, no pull_request_target,
# no checkout in the comment workflow, and (if installed) actionlint. No network.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; ex="$here/../examples"; failed=0
bad() { echo "FAIL $1"; failed=1; }
command -v ruby >/dev/null || { echo "FAIL ruby is required"; exit 1; }
for f in "$ex"/*.yml; do
  ruby -ryaml -e 'YAML.load_file(ARGV[0])' "$f" 2>/dev/null || bad "$f is not valid YAML"
  grep -E '^\s*-?\s*uses:' "$f" | grep -vE '@[0-9a-f]{40}( |$)' && bad "$f has an unpinned action"
  grep -q 'pull_request_target' <(grep -v '^\s*#' "$f") && bad "$f uses pull_request_target"
  grep -E 'ref:\s*\$\{\{\s*github\.(event\.pull_request\.head|head_ref)' "$f" && bad "$f checks out PR code by ref"
done
grep -q 'actions/checkout' "$ex/fork-safe-comment.yml" && bad "comment workflow checks out code"
grep -q 'pull-requests: write' "$ex/fork-safe-build.yml" && bad "build workflow has write access"
if command -v actionlint >/dev/null; then actionlint "$ex"/*.yml || bad "actionlint"; fi
[ $failed -eq 0 ] && echo "examples ok"
exit $failed
