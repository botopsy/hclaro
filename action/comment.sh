#!/usr/bin/env bash
# Writes the report to the job summary and upserts one pull request comment.
# Inputs (env): REPORT FORMAT COMMENT GH_TOKEN REPO PR_NUMBER FAIL_ON_ERROR [MAX_BODY] [HTML_REPORT_URL]
# Only the generated Markdown is ever posted; error text from gh is never echoed.
set -uo pipefail
MARK='<!-- hclaro-plan-review -->'
MAX="${MAX_BODY:-65000}"
rc=0
problem() { # message: warn, and fail only when fail-on-comment-error is set
  echo "::warning::hclaro comment: $1"
  [ "${FAIL_ON_ERROR:-false}" = true ] && rc=1
  return 0
}
[ -f "${REPORT:-}" ] || { echo "::error::report file not found"; exit 1; }

# Full report always goes to the job summary (Markdown only).
if [ "${FORMAT:-markdown}" = markdown ] && [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  cat "$REPORT" >> "$GITHUB_STEP_SUMMARY"
fi
[ "${COMMENT:-false}" = true ] || exit 0

if [ "${FORMAT:-markdown}" != markdown ]; then problem "comments need format: markdown"; exit $rc; fi
if [ -z "${GH_TOKEN:-}" ]; then problem "github-token is empty, no comment posted"; exit $rc; fi
if ! [[ "${PR_NUMBER:-}" =~ ^[0-9]+$ ]]; then problem "not a pull request event, no comment posted"; exit $rc; fi
if ! [[ "${REPO:-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then problem "invalid repository, no comment posted"; exit $rc; fi

tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
{ printf '%s\n' "$MARK"; cat "$REPORT"; } > "$tmp/body"
if [ "$(wc -c < "$tmp/body")" -gt "$MAX" ]; then
  # Cut before the last "## " heading that fits, so no section is left half open.
  # shortcut: no heading in range falls back to the last line break; upgrade if reports grow nested <details>.
  note=$'\n\n_Report truncated. The full report is in the job summary and the workflow artifacts._\n'
  head -c $((MAX - ${#note} - 1)) "$tmp/body" > "$tmp/cut"
  cutat="$(grep -n '^##' "$tmp/cut" | tail -n1 | cut -d: -f1)"
  if [ -n "$cutat" ] && [ "$cutat" -gt 1 ]; then head -n $((cutat - 1)) "$tmp/cut"; else sed '$d' "$tmp/cut"; fi > "$tmp/body"
  printf '%s' "$note" >> "$tmp/body"
fi

# Appended after truncation so it always survives. Only a plain https URL is linked (no markup can ride along).
if [[ "${HTML_REPORT_URL:-}" =~ ^https://[A-Za-z0-9._~:/?#@!$\&\'*+,=%-]+$ ]]; then
  printf '\n\n📄 [Detailed HTML report](<%s>)\n' "$HTML_REPORT_URL" >> "$tmp/body"
fi

fail() { # exit status text of last gh call -> fixed message
  if grep -q 'HTTP 401' "$tmp/err"; then problem "token rejected (401), no comment posted"
  elif grep -q 'HTTP 403' "$tmp/err"; then problem "token lacks pull-requests: write (403), no comment posted"
  elif grep -q 'HTTP 404' "$tmp/err"; then problem "pull request not found or not visible to the token (404), no comment posted"
  else problem "GitHub API call failed, no comment posted"; fi
}
api="repos/$REPO/issues"
# Only comments written by the Actions bot count; a marker pasted by a user cannot redirect the update.
ids="$(gh api --paginate "$api/$PR_NUMBER/comments" --jq \
  ".[] | select(.user.login==\"github-actions[bot]\" and .user.type==\"Bot\" and (.body|startswith(\"$MARK\"))) | .id" 2>"$tmp/err")" \
  || { fail; exit $rc; }
id="$(printf '%s\n' "$ids" | head -n1)"
if [ -n "$id" ]; then
  gh api -X PATCH "$api/comments/$id" -F "body=@$tmp/body" >/dev/null 2>"$tmp/err" || { fail; exit $rc; }
else
  gh api -X POST "$api/$PR_NUMBER/comments" -F "body=@$tmp/body" >/dev/null 2>"$tmp/err" || { fail; exit $rc; }
fi
exit $rc
