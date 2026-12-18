#!/usr/bin/env bash
# Tests action/install.sh with fake curl/gh on PATH and a synthetic release. No network.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(mktemp -d)"; trap 'rm -rf "$root"' EXIT
V=1.2.3; pass=0; failed=0

mk_release() { # dir: synthetic archives whose "hclaro" prints its version, plus a checksums file
  local d="$1" n t
  for t in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
    n="hclaro_${V}_$t"; mkdir -p "$d/stage/$n"
    printf '#!/bin/sh\necho "hclaro %s"\n' "$V" > "$d/stage/$n/hclaro"; chmod +x "$d/stage/$n/hclaro"
    tar -C "$d/stage" -czf "$d/$n.tar.gz" "$n"
  done
  (cd "$d" && if command -v sha256sum >/dev/null; then sha256sum hclaro_*.tar.gz; else shasum -a 256 hclaro_*.tar.gz; fi > "hclaro_${V}_checksums.txt")
}
mkdir -p "$root/bin" "$root/rel"; mk_release "$root/rel"
cat > "$root/bin/curl" <<'F'
#!/bin/sh
# fake curl: serves $FAKE_RELEASE/<basename of url> and records the URL.
while [ $# -gt 0 ]; do case "$1" in -o) out=$2; shift 2;; -*) shift;; *) url=$1; shift;; esac; done
echo "$url" >> "$FAKE_LOG"
f="$FAKE_RELEASE/${url##*/}"; [ -f "$f" ] || exit 22; cp "$f" "$out"
F
cat > "$root/bin/gh" <<'F'
#!/bin/sh
echo "gh $*" >> "$FAKE_LOG"
[ -z "$FAKE_GH_FAIL" ]
F
chmod +x "$root/bin/curl" "$root/bin/gh"

# run NAME ok|fail [VAR=val ...]: a failing run must leave GITHUB_PATH empty.
run() {
  local name="$1" want="$2"; shift 2
  local t; t="$(mktemp -d "$root/t.XXXXXX")"; : > "$t/log"; : > "$t/path"
  env -i PATH="${FAKE_PATH:-$root/bin:/usr/bin:/bin}" HOME="$t" TMPDIR="$t" RUNNER_TEMP="$t" \
    FAKE_RELEASE="$root/rel" FAKE_LOG="$t/log" FAKE_GH_FAIL= GITHUB_PATH="$t/path" \
    VERSION="$V" RUNNER_OS=Linux RUNNER_ARCH=X64 "$@" bash "$here/../install.sh" > "$t/out" 2>&1
  local rc=$? ok=1
  if [ "$want" = ok ]; then { [ $rc -eq 0 ] && [ -s "$t/path" ]; } || ok=0; else { [ $rc -ne 0 ] && [ ! -s "$t/path" ]; } || ok=0; fi
  LAST="$t"
  if [ $ok = 1 ]; then pass=$((pass+1)); echo "ok   $name"; else failed=$((failed+1)); echo "FAIL $name (rc=$rc)"; cat "$t/out"; fi
}
check() { # NAME file pattern [-v to require absence]
  if grep -q -- "$3" "$2"; then [ "${4:-}" = -v ] && { failed=$((failed+1)); echo "FAIL $1"; return; }; else [ "${4:-}" = -v ] || { failed=$((failed+1)); echo "FAIL $1"; return; }; fi
  pass=$((pass+1)); echo "ok   $1"
}

run "good archive installs" ok
check "attestation is pinned to the release tag" "$LAST/log" "attestation verify .* --source-ref refs/tags/v$V"
check "attestation uses the signer workflow" "$LAST/log" "attestation verify .* --signer-workflow botopsy/hclaro/.github/workflows/release.yml"
check "downloads the exact tag" "$LAST/log" "releases/download/v$V/"
run "darwin arm64 installs" ok RUNNER_OS=macOS RUNNER_ARCH=ARM64
run "version unset fails" fail VERSION=
run "latest fails" fail VERSION=latest
run "leading v fails" fail VERSION=v$V
run "unsupported arch fails" fail RUNNER_ARCH=X86
run "unsupported os fails" fail RUNNER_OS=FreeBSD
run "windows arm64 fails" fail RUNNER_OS=Windows RUNNER_ARCH=ARM64
run "bad attestation fails" fail FAKE_GH_FAIL=1
cp -R "$root/rel" "$root/rel-bad"; echo tampered >> "$root/rel-bad/hclaro_${V}_linux_amd64.tar.gz"
run "checksum mismatch fails" fail FAKE_RELEASE="$root/rel-bad"
check "mismatch is reported" "$LAST/out" "checksum mismatch"
check "attestation not reached after mismatch" "$LAST/log" "attestation verify" -v
run "missing release fails" fail FAKE_RELEASE="$root/none"
# PATH with the needed tools linked one by one and no gh, even where the host ships gh in /usr/bin.
mkdir -p "$root/nogh"; ln -s "$root/bin/curl" "$root/nogh/curl"
for t in bash tar gzip grep mktemp sha256sum shasum tr chmod mkdir cp rm; do
  p="$(command -v "$t" 2>/dev/null)" && [ -x "$p" ] && ln -sf "$p" "$root/nogh/$t"
done
FAKE_PATH="$root/nogh" run "missing gh fails" fail
check "missing gh is reported" "$LAST/out" "'gh'"
echo "passed=$pass failed=$failed"; [ $failed -eq 0 ]
