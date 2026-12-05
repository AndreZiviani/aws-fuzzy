#!/usr/bin/env bash
#
# Update the session-manager-plugin binaries embedded under assets/plugin.
#
#   ./update_assets.sh [VERSION]
#
# VERSION defaults to the one AWS publishes as latest. Every target is taken
# at that one version, and assets/plugin is only touched once all six
# binaries have been obtained and verified, so a failure leaves the
# embedded binaries as they were.
#
# Sources, all official:
#   - darwin, linux amd64/arm64, windows: the AWS distribution bucket
#     (https://s3.amazonaws.com/session-manager-downloads/plugin/VERSION/)
#   - linux_arm: AWS publishes no 32-bit ARM package, so it is built from
#     the aws/session-manager-plugin repository at the VERSION tag, with the
#     upstream build-arm flags and the Go toolchain of the official linux
#     binaries.
#
# Verification:
#   - linux .deb packages and the binaries inside them: GPG signatures
#     published by AWS, checked against the AWS signing key below.
#   - macOS: the signed .pkg installer must pass pkgutil, and its binary
#     must be byte-identical to the one in the bundle zip, which also has
#     to pass codesign. Needs macOS; SKIP_MACOS_SIGNATURE=1 skips it.
#   - windows: AWS publishes no detached signature. The Authenticode
#     signature (Amazon Web Services, Inc., AWS Systems Manager) is checked
#     with osslsigncode when it is installed; otherwise the script warns.
#   - every binary: architecture with file(1), GOOS/GOARCH from the Go
#     build info, the version string inside the binary, and the output of
#     --version for the binary that runs on this host.
#
# Needs: bash, curl, unzip, tar, dpkg-deb (or bsdtar, or GNU ar), file,
# gpg, git, go.
# KEEP_TMP=1 keeps the work directory for inspection.

set -euo pipefail

cd "$(dirname "$0")"
ASSETS="$PWD/assets/plugin"
BASE=https://s3.amazonaws.com/session-manager-downloads/plugin
SOURCE_REPO=https://github.com/aws/session-manager-plugin.git

# AWS Systems Manager Session Manager Plugin Linux Signer Key, from
# https://docs.aws.amazon.com/systems-manager/latest/userguide/install-plugin-linux-verify-signature.html
SIGNING_KEY_FPR=7959637124CE093AD501D47A2C4D4AFF6F6757EE
SIGNING_KEY='-----BEGIN PGP PUBLIC KEY BLOCK-----

mFIEZ5ERQxMIKoZIzj0DAQcCAwQjuZy+IjFoYg57sLTGhF3aZLBaGpzB+gY6j7Ix
P7NqbpXyjVj8a+dy79gSd64OEaMxUb7vw/jug+CfRXwVGRMNtIBBV1MgU1NNIFNl
c3Npb24gTWFuYWdlciA8c2Vzc2lvbi1tYW5hZ2VyLXBsdWdpbi1zaWduZXJAYW1h
em9uLmNvbT4gKEFXUyBTeXN0ZW1zIE1hbmFnZXIgU2Vzc2lvbiBNYW5hZ2VyIFBs
dWdpbiBMaW51eCBTaWduZXIgS2V5KYkBAAQQEwgAqAUCZ5ERQ4EcQVdTIFNTTSBT
ZXNzaW9uIE1hbmFnZXIgPHNlc3Npb24tbWFuYWdlci1wbHVnaW4tc2lnbmVyQGFt
YXpvbi5jb20+IChBV1MgU3lzdGVtcyBNYW5hZ2VyIFNlc3Npb24gTWFuYWdlciBQ
bHVnaW4gTGludXggU2lnbmVyIEtleSkWIQR5WWNxJM4JOtUB1HosTUr/b2dX7gIe
AwIbAwIVCAAKCRAsTUr/b2dX7rO1AQCa1kig3lQ78W/QHGU76uHx3XAyv0tfpE9U
oQBCIwFLSgEA3PDHt3lZ+s6m9JLGJsy+Cp5ZFzpiF6RgluR/2gA861M=
=2DQm
-----END PGP PUBLIC KEY BLOCK-----'

# Apple Developer ID of AMZN Mobile LLC, which signs the macOS installer
# and the binaries inside it (seen on the 1.2.896.0 installers).
MACOS_SIGNER='Developer ID Installer: AMZN Mobile LLC (94KV3E626L)'
MACOS_TEAM_ID=94KV3E626L

log() { printf '==> %s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

for tool in curl unzip tar file gpg git go; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
command -v dpkg-deb >/dev/null || command -v bsdtar >/dev/null || command -v ar >/dev/null ||
  die "dpkg-deb, bsdtar or ar is required"

VERSION="${1:-$(curl -fsSL "$BASE/latest/VERSION")}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "unexpected version: $VERSION"
log "session-manager-plugin $VERSION"

TMP="$(mktemp -d "${TMPDIR:-/tmp}/ssm-plugin.XXXXXX")"
if [[ "${KEEP_TMP:-}" == 1 ]]; then
  log "work directory: $TMP"
else
  trap 'rm -rf "$TMP"' EXIT
fi
OUT="$TMP/out"
mkdir -p "$OUT"

fetch() { # fetch <path under BASE/VERSION> <destination>
  log "download $BASE/$VERSION/$1"
  curl -fsSL --retry 3 -o "$2" "$BASE/$VERSION/$1"
}

# A private keyring, so the user keyring is neither read nor changed.
export GNUPGHOME="$TMP/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --import <<<"$SIGNING_KEY"
KEYS="$(gpg --batch --with-colons --fingerprint)"
grep -q "^fpr:::::::::$SIGNING_KEY_FPR:$" <<<"$KEYS" ||
  die "imported key does not have fingerprint $SIGNING_KEY_FPR"

gpg_verify() { # gpg_verify <signature> <file>
  local status
  status="$(gpg --batch --status-fd 1 --verify "$1" "$2" 2>/dev/null)" || die "bad signature on $2"
  grep -q "^\[GNUPG:\] VALIDSIG $SIGNING_KEY_FPR " <<<"$status" || die "$2 is not signed by $SIGNING_KEY_FPR"
  log "signature ok: $(basename "$2")"
}

extract_deb() { # extract_deb <deb> <directory>
  mkdir -p "$2"
  if command -v dpkg-deb >/dev/null; then
    dpkg-deb -x "$1" "$2"
  elif command -v bsdtar >/dev/null; then
    # the macOS ar does not read the GNU member names of a .deb; libarchive does
    (cd "$2" && bsdtar -xf "$1" && bsdtar -xf data.tar.*)
  else
    (cd "$2" && ar x "$1" && tar -xf data.tar.*)
  fi
}

linux_from_deb() { # linux_from_deb <target> <bucket directory>
  local target="$1" dir="$TMP/$1"
  mkdir -p "$dir"
  fetch "$2/session-manager-plugin.deb" "$dir/plugin.deb"
  fetch "$2/session-manager-plugin.deb.sig" "$dir/plugin.deb.sig"
  fetch "$2/session-manager-plugin.sig" "$dir/plugin.sig"
  gpg_verify "$dir/plugin.deb.sig" "$dir/plugin.deb"
  extract_deb "$dir/plugin.deb" "$dir/root"
  local bin="$dir/root/usr/local/sessionmanagerplugin/bin/session-manager-plugin"
  gpg_verify "$dir/plugin.sig" "$bin"
  mkdir -p "$OUT/$target"
  cp "$bin" "$OUT/$target/session-manager-plugin"
}

macos_signature() { # macos_signature <bucket directory> <binary>
  if [[ "${SKIP_MACOS_SIGNATURE:-}" == 1 ]]; then
    log "WARNING: macOS signature check skipped for $1"
    return
  fi
  if ! command -v pkgutil >/dev/null || ! command -v codesign >/dev/null; then
    die "the macOS signature check needs macOS (or set SKIP_MACOS_SIGNATURE=1)"
  fi
  local dir="$TMP/$1-pkg"
  mkdir -p "$dir"
  fetch "$1/session-manager-plugin.pkg" "$dir/plugin.pkg"
  local sig
  sig="$(pkgutil --check-signature "$dir/plugin.pkg")" || die "$1 installer signature check failed"
  if ! grep -q "Status: signed by a developer certificate issued by Apple" <<<"$sig" ||
    ! grep -qF "1. $MACOS_SIGNER" <<<"$sig"; then
    die "$1 installer is not signed by $MACOS_SIGNER"
  fi
  pkgutil --expand-full "$dir/plugin.pkg" "$dir/expanded"
  local pkgbin
  pkgbin="$(find "$dir/expanded" -type f -path '*/bin/session-manager-plugin' -print -quit)"
  [[ -n "$pkgbin" ]] || die "no session-manager-plugin in the $1 installer"
  cmp -s "$pkgbin" "$2" || die "$1 bundle binary differs from the signed installer binary"
  codesign --verify --strict "$2" || die "codesign rejects the $1 binary"
  # captured first: under pipefail, grep -q closing the pipe early can make
  # the writer fail with SIGPIPE
  local details
  details="$(codesign -dv "$2" 2>&1)"
  grep -q "^TeamIdentifier=$MACOS_TEAM_ID$" <<<"$details" ||
    die "$1 binary is not signed by team $MACOS_TEAM_ID"
  log "signature ok: $1 installer and binary (team $MACOS_TEAM_ID)"
}

darwin_from_bundle() { # darwin_from_bundle <target> <bucket directory>
  local target="$1" dir="$TMP/$1"
  mkdir -p "$dir"
  fetch "$2/sessionmanager-bundle.zip" "$dir/bundle.zip"
  unzip -q "$dir/bundle.zip" -d "$dir"
  local bin="$dir/sessionmanager-bundle/bin/session-manager-plugin"
  macos_signature "$2" "$bin"
  mkdir -p "$OUT/$target"
  cp "$bin" "$OUT/$target/session-manager-plugin"
}

windows_from_zip() {
  local dir="$TMP/windows_amd64"
  mkdir -p "$dir"
  fetch windows/SessionManagerPlugin.zip "$dir/plugin.zip"
  unzip -q "$dir/plugin.zip" -d "$dir"
  unzip -q "$dir/package.zip" -d "$dir/package"
  local bin="$dir/package/bin/session-manager-plugin.exe"
  if command -v osslsigncode >/dev/null; then
    local sig
    sig="$(osslsigncode verify -in "$bin")" || die "Authenticode signature check failed"
    grep -qF "/O=Amazon Web Services, Inc./OU=AWS Systems Manager/" <<<"$sig" ||
      die "session-manager-plugin.exe is not signed by Amazon Web Services, Inc."
    log "signature ok: session-manager-plugin.exe (Authenticode)"
  else
    log "WARNING: osslsigncode not installed, Authenticode signature not checked"
  fi
  mkdir -p "$OUT/windows_amd64"
  cp "$bin" "$OUT/windows_amd64/session-manager-plugin.exe"
}

linux_arm_from_source() {
  local src="$TMP/source"
  log "clone $SOURCE_REPO at tag $VERSION"
  git clone --quiet --depth 1 --branch "$VERSION" "$SOURCE_REPO" "$src" 2>/dev/null
  log "source commit $(git -C "$src" rev-parse HEAD)"

  # Build with the Go release AWS used for the official linux_arm64 binary.
  local gover
  gover="$(go version "$OUT/linux_arm64/session-manager-plugin" | awk '{print $NF}')"
  [[ "$gover" =~ ^go[0-9.]+$ ]] || die "cannot read the Go version of the official binary"
  # The go command does not switch toolchains in GOPATH mode, which this
  # build needs, so fetch the toolchain in module mode and run it directly.
  local gobin
  gobin="$(cd "$TMP" && GOTOOLCHAIN="$gover" GO111MODULE=on go env GOROOT)/bin/go"
  [[ "$("$gobin" env GOVERSION)" == "$gover" ]] || die "could not get the $gover toolchain"
  log "build linux_arm with $gover"

  # The repository sets the version used by local builds to 1.3.0.0; release
  # builds write the release version to VERSION and regenerate version.go,
  # which is what the upstream checkstyle target does.
  printf '%s' "$VERSION" >"$src/VERSION"
  (
    cd "$src"
    export GOTOOLCHAIN=local GO111MODULE=off GOFLAGS='' CGO_ENABLED=0
    export GOPATH="$src/build/private:$src/vendor"
    "$gobin" run src/version/versiongenerator/version-gen.go >/dev/null
    # upstream copy-src: the import path is resolved from this GOPATH copy
    mkdir -p build/private/src/github.com/aws/session-manager-plugin
    cp -R src build/private/src/github.com/aws/session-manager-plugin/
    # upstream build-arm flags, plus -trimpath and an empty build ID, which
    # make the output independent of the work directory: two runs give the
    # same bytes, so anyone can rebuild and compare
    GOOS=linux GOARCH=arm GOARM=6 "$gobin" build -trimpath \
      -ldflags "-s -w -buildid= -extldflags=-Wl,-z,now,-z,relro,-z,defs" \
      -o "$OUT/linux_arm/session-manager-plugin" \
      src/sessionmanagerplugin-main/main.go
  )
  [[ "$(go version "$OUT/linux_arm/session-manager-plugin" | awk '{print $NF}')" == "$gover" ]] ||
    die "linux_arm was not built with $gover"
}

check_binary() { # check_binary <target> <expected file(1) pattern> <GOOS> <GOARCH> [GOARM]
  local target="$1" bin
  bin="$(ls "$OUT/$target"/session-manager-plugin*)"
  local desc info
  desc="$(file -b "$bin")"
  grep -Eq "$2" <<<"$desc" || die "$target: unexpected file type: $desc"
  info="$(go version -m "$bin")"
  grep -Eq "GOOS=$3\$" <<<"$info" || die "$target: built for another GOOS"
  grep -Eq "GOARCH=$4\$" <<<"$info" || die "$target: built for another GOARCH"
  if [[ -n "${5:-}" ]]; then
    grep -Eq "GOARM=$5\$" <<<"$info" || die "$target: built for another GOARM"
  fi
  grep -aqF "$VERSION" "$bin" || die "$target: version $VERSION not found in the binary"
  if [[ "$3/$4" == "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" ]]; then
    local reported
    reported="$("$bin" --version)"
    [[ "$reported" == "$VERSION" ]] || die "$target: --version reports $reported"
    log "$target: --version $reported"
  fi
  log "$target: $desc, $(awk 'NR==1 {print $2}' <<<"$info")"
}

linux_from_deb linux_amd64 ubuntu_64bit
linux_from_deb linux_arm64 ubuntu_arm64
darwin_from_bundle darwin_amd64 mac
darwin_from_bundle darwin_arm64 mac_arm64
windows_from_zip
linux_arm_from_source

check_binary darwin_amd64 '^Mach-O 64-bit executable x86_64' darwin amd64
check_binary darwin_arm64 '^Mach-O 64-bit executable arm64' darwin arm64
check_binary linux_amd64 '^ELF 64-bit LSB .*x86-64' linux amd64
check_binary linux_arm64 '^ELF 64-bit LSB .*ARM aarch64' linux arm64
check_binary linux_arm '^ELF 32-bit LSB .*ARM, EABI5' linux arm 6
check_binary windows_amd64 '^PE32\+ executable .*x86-64' windows amd64

log "all targets verified, updating $ASSETS"
for target in darwin_amd64 darwin_arm64 linux_amd64 linux_arm linux_arm64 windows_amd64; do
  for bin in "$OUT/$target"/*; do
    install -m 0755 "$bin" "$ASSETS/$target/$(basename "$bin")"
  done
done
if command -v sha256sum >/dev/null; then
  (cd "$ASSETS" && sha256sum -- */session-manager-plugin*)
else
  (cd "$ASSETS" && shasum -a 256 -- */session-manager-plugin*)
fi
