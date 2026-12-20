#!/usr/bin/env bash
# Tests action/comment.sh with a fake gh on PATH holding synthetic PR comments. No network.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(mktemp -d)"; trap 'rm -rf "$root"' EXIT
pass=0; failed=0; MARK='<!-- hclaro-plan-review -->'
mkdir -p "$root/bin"
cat > "$root/bin/gh" <<'F'
#!/bin/bash
# fake gh: records calls (and body files), "lists" comments via the jq filter, fails on FAKE_GH_ERR=<text>.
echo "gh $*" >> "$FAKE_LOG"
[ -n "$FAKE_GH_ERR" ] && { echo "$FAKE_GH_ERR" >&2; exit 1; }
for a in "$@"; do case "$a" in body=@*) cp "${a#body=@}" "$FAKE_LOG.body";; esac; done
case "$*" in
  *--paginate*) cat "$FAKE_COMMENTS" | jq -r "$(printf '%s\n' "$@" | sed -n '/^\.\[\]/p')" ;;
esac
F
chmod +x "$root/bin/gh"
command -v jq >/dev/null || { echo "jq required"; exit 1; }

report() { printf '## Plan review\n\nsmall report\n' > "$root/report.md"; }
comments() { printf '%s' "$1" > "$root/comments.json"; }
bot='{"id":7,"user":{"login":"github-actions[bot]","type":"Bot"},"body":"<!-- hclaro-plan-review -->\nold"}'
spoof='{"id":3,"user":{"login":"mallory","type":"User"},"body":"<!-- hclaro-plan-review -->\nfake"}'

# run NAME WANT_RC [VAR=val ...]
run() {
  local name="$1" want="$2"; shift 2
  local t; t="$(mktemp -d "$root/t.XXXXXX")"; : > "$t/log"; : > "$t/sum"
  env -i PATH="$root/bin:/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin" TMPDIR="$t" FAKE_LOG="$t/log" FAKE_GH_ERR= FAKE_COMMENTS="$root/comments.json" \
    GITHUB_STEP_SUMMARY="$t/sum" REPORT="$root/report.md" FORMAT=markdown COMMENT=true GH_TOKEN=tok REPO=o/r PR_NUMBER=5 FAIL_ON_ERROR=false \
    "$@" bash "$here/../comment.sh" > "$t/out" 2>&1
  local rc=$?; LAST="$t"
  if [ $rc -eq "$want" ]; then pass=$((pass+1)); echo "ok   $name"; else failed=$((failed+1)); echo "FAIL $name (rc=$rc want $want)"; cat "$t/out"; fi
}
check() { # NAME file pattern [-v]
  if grep -q -- "$3" "$2"; then [ "${4:-}" = -v ] && { failed=$((failed+1)); echo "FAIL $1"; return; }; else [ "${4:-}" = -v ] || { failed=$((failed+1)); echo "FAIL $1"; return; }; fi
  pass=$((pass+1)); echo "ok   $1"
}

report; comments '[]'
run "first run creates" 0
check "POST to the PR" "$LAST/log" "api -X POST repos/o/r/issues/5/comments"
check "body starts with the marker" "$LAST/log.body" "^$MARK"
check "summary has the report" "$LAST/sum" "small report"

comments "[$bot]"
run "rerun updates" 0
check "PATCH the bot comment" "$LAST/log" "api -X PATCH repos/o/r/issues/comments/7"
check "no POST on update" "$LAST/log" "-X POST" -v
check "nothing is deleted" "$LAST/log" "DELETE" -v

comments "[$spoof]"
run "spoofed marker is ignored" 0
check "creates instead of patching the user's comment" "$LAST/log" "-X POST"
check "never patches the spoofed comment" "$LAST/log" "comments/3" -v

comments '[]'
run "403 warns, job succeeds" 0 FAKE_GH_ERR="gh: Resource not accessible (HTTP 403)"
check "403 warning" "$LAST/out" "::warning::.*pull-requests: write"
run "403 fails with fail-on-comment-error" 1 FAKE_GH_ERR="HTTP 403" FAIL_ON_ERROR=true
run "404 warns" 0 FAKE_GH_ERR="HTTP 404"
check "404 warning" "$LAST/out" "::warning::.*404"
run "401 warns" 0 FAKE_GH_ERR="HTTP 401"
check "401 warning" "$LAST/out" "::warning::.*401"
check "gh error text is not echoed" "$LAST/out" "HTTP 401" -v
run "missing token warns" 0 GH_TOKEN=
check "missing token warning" "$LAST/out" "::warning::.*github-token"
check "no api call without token" "$LAST/log" "gh" -v
run "missing token fails when asked" 1 GH_TOKEN= FAIL_ON_ERROR=true
run "non-PR event warns" 0 PR_NUMBER=
check "non-PR warning" "$LAST/out" "::warning::.*pull request"
check "summary still written on non-PR" "$LAST/sum" "small report"
run "bad repo is refused" 0 REPO='o/r;x'
check "no api call for bad repo" "$LAST/log" "gh" -v
run "html format is not commented" 0 FORMAT=html
check "html not posted" "$LAST/log" "gh" -v
run "comment=false only writes summary" 0 COMMENT=false
check "no api call" "$LAST/log" "gh" -v
check "summary written" "$LAST/sum" "small report"

# oversize: many sections, cut at a heading, pointer added, within the limit
{ for i in $(seq 1 40); do printf '## Section %s\n\n' "$i"; for j in 1 2 3 4 5; do printf 'line %s of section %s padding padding padding padding\n' "$j" "$i"; done; printf '\n'; done; } > "$root/report.md"
run "oversize body is cut" 0 MAX_BODY=2000
[ "$(wc -c < "$LAST/log.body")" -le 2000 ] && { pass=$((pass+1)); echo "ok   body within limit"; } || { failed=$((failed+1)); echo "FAIL body within limit"; }
check "truncation pointer" "$LAST/log.body" "Report truncated"
check "cut at a section boundary" "$LAST/log.body" "^line [0-9] of section [0-9]* padding padding padding padding$"
[ -z "$(grep -v -e '^$' -e '^## Section [0-9]*$' -e '^line [0-9] of section [0-9]* padding padding padding padding$' -e 'truncated' -e 'hclaro-plan' "$LAST/log.body")" ] && { pass=$((pass+1)); echo "ok   no partial line"; } || { failed=$((failed+1)); echo "FAIL no partial line"; }
check "full report in summary" "$LAST/sum" "Section 40"

# HTML report link: https only, appended after any truncation
report; comments '[]'
run "html link added" 0 HTML_REPORT_URL=https://github.com/o/r/actions/runs/1/artifacts/2
check "link in comment" "$LAST/log.body" 'Detailed HTML report\](<https://github.com/o/r/actions/runs/1/artifacts/2>)'
for bad in 'http://example.test/x' 'https://x.test/a)[b](https://evil.test' 'https://x.test/a b' 'javascript:alert(1)'; do
  run "bad link ignored: $bad" 0 HTML_REPORT_URL="$bad"
  check "no link for $bad" "$LAST/log.body" "Detailed HTML report" -v
done
{ for i in $(seq 1 40); do printf '## Section %s\n\nline padding padding padding padding\n\n' "$i"; done; } > "$root/report.md"
run "link survives truncation" 0 MAX_BODY=2000 HTML_REPORT_URL=https://github.com/o/r/actions/runs/1/artifacts/2
check "truncated and linked" "$LAST/log.body" "Report truncated"
check "link after truncation" "$LAST/log.body" "Detailed HTML report"

echo "$pass passed, $failed failed"; [ $failed -eq 0 ]
