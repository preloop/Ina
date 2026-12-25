#!/bin/sh
# Build the CLI binaries, notices, signed manifest and installer.
set -eu
set +x
: "${INA_RELEASE_KEY:?Set INA_RELEASE_KEY to an external Ed25519 PEM file}"
case "$INA_RELEASE_KEY" in
  /*) ;;
  *) INA_RELEASE_KEY="$PWD/$INA_RELEASE_KEY" ;;
esac
cd "$(dirname "$0")/.."
umask 022
case "$(openssl version)" in
  OpenSSL\ [3456789].*|OpenSSL\ [1-9][0-9].*) ;;
  *) echo 'OpenSSL 3 or newer required' >&2; exit 1 ;;
esac
if [ "$(uname -s)" != Darwin ]; then
  echo 'A macOS build host is required to sign and verify the Darwin binaries' >&2
  exit 1
fi
if [ -L dist ] || [ -L dist/downloads ]; then
  echo 'Unsafe dist layout' >&2; exit 1
fi
build=$(mktemp -d .ina-build.XXXXXXXX)
trap 'rm -rf "$build"' EXIT
downloads=$build/downloads
mkdir "$downloads"
openssl pkey -in "$INA_RELEASE_KEY" -pubout -out "$downloads/public.pem"
openssl pkey -pubin -in "$downloads/public.pem" -text -noout | grep -qi ED25519 || {
  echo 'Expected an Ed25519 key' >&2; exit 1
}
# GOENV=off keeps persistent settings, such as linker flags, out of the build.
export GOENV=off CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 GOTOOLCHAIN=local GOPROXY=off GOWORK=off GOFLAGS=
# The official distribution keeps the license in GOROOT. Homebrew keeps the
# toolchain in libexec and the license one directory above it.
goroot=$(go env GOROOT)
go_license=
for candidate in "$goroot/LICENSE" "$goroot/../LICENSE"; do
  if [ -f "$candidate" ] && [ -r "$candidate" ] && grep -q 'The Go Authors' "$candidate"; then
    go_license=$candidate
    break
  fi
done
if [ -z "$go_license" ]; then
  printf 'Go toolchain license missing or unreadable at %s\n' "$goroot/LICENSE" >&2
  exit 1
fi
{
  cat NOTICE
  printf '\nIna LICENSE (Apache License 2.0)\nhttps://github.com/preloop/Ina/blob/main/LICENSE\n'
  cat LICENSE
  printf '\nGo toolchain LICENSE\n'
  printf 'The vendored golang.org/x packages in the Go standard library are covered by the same license.\n\n'
  cat "$go_license"
} > "$downloads/NOTICES.txt"
for target in darwin-arm64 linux-amd64 darwin-amd64; do
  GOOS=${target%-*} GOARCH=${target#*-} \
    go build -trimpath -buildvcs=false -o "$downloads/ina-$target" ./cmd/ina
done
for binary in "$downloads"/ina-darwin-*; do
  if ! codesign --verify --strict "$binary" 2>/dev/null; then
    codesign -s - --timestamp=none "$binary"
  fi
  codesign --verify --strict "$binary"
done
(
  cd "$downloads"
  LC_ALL=C shasum -a 256 ina-darwin-amd64 ina-darwin-arm64 ina-linux-amd64 NOTICES.txt > SHA256SUMS
  openssl pkeyutl -sign -rawin -inkey "$INA_RELEASE_KEY" -in SHA256SUMS -out SHA256SUMS.sig
  openssl pkeyutl -verify -rawin -pubin -inkey public.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
)

manifest_hash() {
  LC_ALL=C awk -v file="$1" '
    $2 == file {
      if (NF != 2 || length($1) != 64 || $1 ~ /[^0-9a-f]/) exit 1
      hash = $1
      count++
    }
    END { if (count != 1) exit 1; print hash }
  ' "$downloads/SHA256SUMS"
}
darwin_arm64=$(manifest_hash ina-darwin-arm64)
darwin_amd64=$(manifest_hash ina-darwin-amd64)
linux_amd64=$(manifest_hash ina-linux-amd64)
sed -e "s/@DARWIN_ARM64_SHA256@/$darwin_arm64/g" \
  -e "s/@DARWIN_AMD64_SHA256@/$darwin_amd64/g" \
  -e "s/@LINUX_AMD64_SHA256@/$linux_amd64/g" \
  scripts/install.sh.in > "$downloads/install.sh"
sh -n "$downloads/install.sh"

for artifact in "$downloads"/*; do
  destination=dist/downloads/${artifact##*/}
  if [ -L "$destination" ] || [ -d "$destination" ]; then
    echo 'Unsafe download destination' >&2; exit 1
  fi
done
mkdir -p dist/downloads
mv -f "$downloads"/* dist/downloads/
