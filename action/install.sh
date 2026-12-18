#!/usr/bin/env bash
# Installs a verified hclaro release. Every failure exits non-zero before anything is put on PATH.
# Env: VERSION (exact semver, required), RUNNER_OS, RUNNER_ARCH, RUNNER_TEMP, GH_TOKEN (for gh),
# optional HCLARO_REPO (default botopsy/hclaro), GITHUB_PATH, GITHUB_OUTPUT.
set -euo pipefail
fail() { echo "::error::hclaro install: $*" >&2; exit 1; }

repo="${HCLARO_REPO:-botopsy/hclaro}"
version="${VERSION:-}"
[ -n "$version" ] || fail "version is required (an exact release such as 1.2.3; 'latest' is not supported)"
printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$' || fail "version '$version' is not an exact semantic version without a leading v"

case "${RUNNER_OS:-}/${RUNNER_ARCH:-}" in
  Linux/X64) target=linux_amd64 ext=tar.gz ;;
  Linux/ARM64) target=linux_arm64 ext=tar.gz ;;
  macOS/X64) target=darwin_amd64 ext=tar.gz ;;
  macOS/ARM64) target=darwin_arm64 ext=tar.gz ;;
  Windows/X64) target=windows_amd64 ext=zip ;;
  *) fail "unsupported platform ${RUNNER_OS:-unknown}/${RUNNER_ARCH:-unknown}" ;;
esac

for tool in curl gh tar; do command -v "$tool" >/dev/null || fail "required tool '$tool' is not on PATH"; done
if command -v sha256sum >/dev/null; then sum=(sha256sum -c -)
elif command -v shasum >/dev/null; then sum=(shasum -a 256 -c -)
else fail "required tool 'sha256sum' (or shasum) is not on PATH"; fi

name="hclaro_${version}_${target}"
archive="$name.$ext"
checksums="hclaro_${version}_checksums.txt"
work="$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/hclaro-install.XXXXXX")"
base="https://github.com/$repo/releases/download/v$version"
for f in "$archive" "$checksums"; do
  curl -fsSL --proto '=https' --tlsv1.2 -o "$work/$f" "$base/$f" || fail "download of $f failed"
done

# Exactly one checksum line for the archive, then verify it.
[ "$(grep -c " $archive\$" "$work/$checksums" || true)" = 1 ] || fail "$checksums has no single entry for $archive"
(cd "$work" && grep " $archive\$" "$checksums" | "${sum[@]}" >/dev/null 2>&1) || fail "checksum mismatch for $archive"

gh attestation verify "$work/$archive" --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" --source-ref "refs/tags/v$version" >/dev/null 2>&1 \
  || fail "provenance attestation for $archive did not verify"

mkdir "$work/x"
if [ "$ext" = zip ]; then
  # Windows' own bsdtar reads zip archives.
  tarbin=tar
  if [ -n "${SYSTEMROOT:-}" ] && command -v cygpath >/dev/null; then tarbin="$(cygpath -u "$SYSTEMROOT")/System32/tar.exe"; fi
  "$tarbin" -xf "$work/$archive" -C "$work/x"
else
  tar -xzf "$work/$archive" -C "$work/x"
fi
exe=hclaro; [ "$ext" = zip ] && exe=hclaro.exe
dir="$work/x/$name"
{ [ -f "$dir/$exe" ] && [ ! -L "$dir/$exe" ]; } || fail "archive does not contain $name/$exe"
chmod +x "$dir/$exe"
got="$("$dir/$exe" --version | tr -d '\r')"
[ "$got" = "hclaro $version" ] || fail "installed binary reports '$got', expected 'hclaro $version'"

if [ -n "${GITHUB_PATH:-}" ]; then echo "$dir" >> "$GITHUB_PATH"; fi
if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "dir=$dir" >> "$GITHUB_OUTPUT"; fi
echo "installed hclaro $version ($target), checksum and attestation verified"
