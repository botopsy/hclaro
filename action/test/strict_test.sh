#!/usr/bin/env bash
# Runs the "Run hclaro ci" step script of action.yml with a fake hclaro. No network.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; failed=0
command -v ruby >/dev/null || { echo "FAIL ruby is required"; exit 1; }
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
ruby -ryaml -e 'puts YAML.load_file(ARGV[0])["runs"]["steps"].find { |s| s["id"] == "run" }["run"]' "$here/../action.yml" > "$tmp/step.sh"
mkdir "$tmp/bin"
printf '#!/bin/sh\necho "$@" > "%s/args"\nexit "${FAKE_RC:-0}"\n' "$tmp" > "$tmp/bin/hclaro"; chmod +x "$tmp/bin/hclaro"
run() { # name want-exit want-policy-failed(true|"") env...
  local name=$1 want=$2 pf=$3; shift 3
  : > "$tmp/out"; rm -f "$tmp/args"
  env PATH="$tmp/bin:$PATH" RUNNER_TEMP="$tmp" GITHUB_OUTPUT="$tmp/out" PLAN=p.json FORMAT=markdown REPORT= "$@" bash "$tmp/step.sh" >/dev/null 2>&1
  local got=$?
  [ "$got" -eq "$want" ] || { echo "FAIL $name: exit $got, want $want"; failed=1; }
  grep -q 'policy-failed=true' "$tmp/out" && got_pf=true || got_pf=
  [ "$got_pf" = "$pf" ] || { echo "FAIL $name: policy-failed '$got_pf', want '$pf'"; failed=1; }
}
run "strict off, no flag"      0 ""   STRICT=false
grep -q -- --strict "$tmp/args" && { echo "FAIL --strict passed when off"; failed=1; }
run "strict on passes flag"    0 ""   STRICT=true
grep -q -- --strict "$tmp/args" || { echo "FAIL --strict not passed"; failed=1; }
run "exit 4 defers failure"    0 true STRICT=true FAKE_RC=4
run "exit 3 fails at once"     3 ""   STRICT=true FAKE_RC=3
run "strict with report"       1 ""   STRICT=true REPORT="$tmp/r.md"
run "bad strict value"         1 ""   STRICT=yes
[ $failed -eq 0 ] && echo "strict ok"
exit $failed
