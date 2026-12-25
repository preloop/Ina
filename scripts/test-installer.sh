#!/bin/sh
# Offline integration test for a macOS release build host.
set -eu
umask 077
export LC_ALL=C
unset INA_NO_TELEMETRY DO_NOT_TRACK

root=$(cd -P "$(dirname "$0")/.." && pwd -P)
temp=$(mktemp -d)
trap 'chmod -N "$temp/mac-home" 2>/dev/null || :; rm -rf "$temp"' 0
temp=$(cd -P "$temp" && pwd -P)
# A checkout with more than the CLI tests its other builds as well.
if [ -f "$root/scripts/test-release.sh" ]; then
  sh "$root/scripts/test-release.sh"
fi
mkdir -p "$temp/scripts" "$temp/cmd/ina" "$temp/mocks"
cp "$root/scripts/build-client.sh" "$temp/scripts/"
template=${INSTALLER_TEMPLATE:-$root/scripts/install.sh.in}
cp "${INITIAL_INSTALLER_TEMPLATE:-$template}" "$temp/scripts/install.sh.in"
cp "$root/go.mod" "$root/NOTICE" "$root/LICENSE" "$temp/"
cat > "$temp/cmd/ina/main.go" <<'EOF'
package main

import (
	"fmt"
	"os"
)

func main() {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	stdin, err := os.Stdin.Stat()
	if err != nil {
		panic(err)
	}
	fmt.Printf("fixture args=%v cwd=%s tty=%t\n", os.Args[1:], dir, stdin.Mode()&os.ModeCharDevice != 0)
}
EOF
openssl genpkey -algorithm Ed25519 -out "$temp/test.pem"
INA_RELEASE_KEY="$temp/test.pem" sh "$temp/scripts/build-client.sh"
# The client build produces downloads and nothing else.
test "$(ls -A "$temp/dist")" = downloads
export DOWNLOADS="$temp/dist/downloads"
(
  cd "$DOWNLOADS"
  openssl pkeyutl -verify -rawin -pubin -inkey public.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
  shasum -a 256 -c SHA256SUMS
  awk '$2 == "NOTICES.txt"' SHA256SUMS | shasum -a 256 -c -
  codesign --verify --strict ina-darwin-arm64
  codesign --verify --strict ina-darwin-amd64
)

cat > "$temp/mocks/curl" <<'EOF'
#!/bin/sh
set -eu
if [ "${7:-}" != --output ]; then
  printf '%s\n' "$HOME" >> "$EVENT_ATTEMPTS"
  test "$#" -eq 13
  test "$1 $2 $3 $4 $5 $6 $7 $8 $9 ${10} ${11} ${13}" = \
    '-q --proto =https --connect-timeout 1 --max-time 2 --silent --header Content-Type: application/json --data https://ina.sh/api/v1/install-events'
  test -x "$HOME/.local/bin/ina"
  if [ "${CHECK_LOCK:-}" = yes ]; then
    /usr/bin/perl -MFcntl=:flock -e '
      open my $lock, "<", $ARGV[0] or die $!;
      flock($lock, LOCK_EX | LOCK_NB) or die $!;
    ' "$HOME/.local/bin"
  fi
  printf '%s\n' "${12}" >> "$HOME/events"
  exit "${EVENT_EXIT:-0}"
fi
test "$#" -eq 11
test "$1 $2 $3 $4 $5 $6 $7 $9 ${10}" = \
  '-q --proto =https --fail --silent --show-error --output --write-out %{http_code}'
test "${11}" = "https://ina.sh/downloads/ina-$TARGET"
test "${NO_DOWNLOAD:-}" != yes
if [ -n "${DOWNLOAD_LOG:-}" ]; then
  printf '%s\n' "$TARGET" >> "$DOWNLOAD_LOG"
  sleep 1
fi
cp "${DOWNLOAD_FIXTURE:-$DOWNLOADS/ina-$TARGET}" "$8"
if [ "${CHANGE_ENTRY:-}" = yes ]; then
  entry=$HOME/.local/bin/ina
  chmod 700 "$entry"
  printf 'fixture changed during download\n' >> "$entry"
  chmod 500 "$entry"
fi
printf '%s' "${HTTP_STATUS:-200}"
EOF
cat > "$temp/mocks/uname" <<'EOF'
#!/bin/sh
case "$1:$TARGET" in
  -s:darwin-*) printf 'Darwin\n' ;;
  -s:linux-amd64) printf 'Linux\n' ;;
  -m:darwin-arm64) printf 'arm64\n' ;;
  -m:*-amd64) printf 'x86_64\n' ;;
  -m:darwin-unsupported) printf 'unsupported\n' ;;
  *) exit 1 ;;
esac
EOF
cat > "$temp/mocks/mv" <<'EOF'
#!/bin/sh
if [ "${FAIL_PUBLISH:-}" = yes ] && [ "${2##*/}" = ina ]; then
  exit 1
fi
exec /bin/mv "$@"
EOF
# Exercise the Linux branch on macOS using the same BSD flock semantics.
cat > "$temp/mocks/flock" <<'EOF'
#!/bin/sh
test "$*" = '-x 9' || exit 1
exec /usr/bin/perl -MFcntl=:flock -e '
  open my $lock, "<&=9" or die $!;
  flock($lock, LOCK_EX) or die $!;
'
EOF
chmod +x "$temp/mocks/curl" "$temp/mocks/uname" "$temp/mocks/mv" "$temp/mocks/flock"
export PATH="$temp/mocks:$PATH"
export EVENT_ATTEMPTS="$temp/attempts"
export TARGET
installer=$DOWNLOADS/install.sh

new_home() {
  HOME="$temp/$1"
  mkdir "$HOME"
  export HOME
}

expect_event() {
  # The POST runs asynchronously. Wait for this invocation only.
  tries=0
  while [ ! -s "$HOME/events" ] && [ "$tries" -lt 100 ]; do
    sleep 0.02
    tries=$((tries+1))
  done
  test "$(cat "$HOME/events")" = "{\"platform\":\"$TARGET\",\"event\":\"$1\"}"
  rm "$HOME/events"
}

reject() {
  export EVENT_ATTEMPTS="$temp/rejected"
  message=$1
  shift
  if /bin/sh "$@" > "$temp/failure" 2>&1; then
    printf 'Expected installer failure for %s\n' "$message" >&2
    exit 1
  fi
  if ! grep -F "$message" "$temp/failure"; then
    cat "$temp/failure" >&2
    exit 1
  fi
}

for TARGET in darwin-arm64 darwin-amd64 linux-amd64; do
  new_home "$TARGET home"
  CHECK_LOCK=yes /bin/sh -s -- --install-only < "$installer" 2> "$temp/disclosure"
  if [ -z "${INITIAL_INSTALLER_TEMPLATE:-}" ]; then
    grep -F "Reporting install ($TARGET)" "$temp/disclosure"
    expect_event install
  fi
  expected=$(awk -v file="ina-$TARGET" '$2 == file { print $1 }' "$DOWNLOADS/SHA256SUMS")
  bin=$HOME/.local/bin
  cmp "$bin/ina" "$DOWNLOADS/ina-$TARGET"
  test "$bin/ina" -ef "$bin/ina-$expected"
  NO_DOWNLOAD=yes /bin/sh "$installer" --install-only
  if [ -z "${INITIAL_INSTALLER_TEMPLATE:-}" ]; then
    expect_event reinstall
  fi
  unlink "$bin/ina"
  NO_DOWNLOAD=yes /bin/sh "$installer" --install-only
  test "$bin/ina" -ef "$bin/ina-$expected"
done

new_home opt-out
INA_NO_TELEMETRY=1 EVENT_ATTEMPTS="$temp/rejected" /bin/sh "$installer" --install-only
DO_NOT_TRACK=1 EVENT_ATTEMPTS="$temp/rejected" /bin/sh "$installer" --install-only
test -x "$HOME/.local/bin/ina"

new_home redirect
(TARGET=darwin-arm64 HTTP_STATUS=302 reject 'Unexpected HTTP status: 302' "$installer" --install-only)
test -z "$(ls -A "$HOME/.local/bin")"

new_home mismatch
printf 'different bytes\n' > "$temp/different"
(TARGET=darwin-arm64 DOWNLOAD_FIXTURE=$temp/different reject 'SHA-256 mismatch:' "$installer" --install-only)
test -z "$(ls -A "$HOME/.local/bin")"

new_home unsigned-home
(
  cd "$temp"
  CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 GOTOOLCHAIN=local GOPROXY=off GOWORK=off GOFLAGS='' \
    go build -trimpath -buildvcs=false -o "$temp/unsigned" ./cmd/ina
)
unsigned=$(shasum -a 256 < "$temp/unsigned")
signed=$(awk '$2 == "ina-darwin-amd64" { print $1 }' "$DOWNLOADS/SHA256SUMS")
sed "s/$signed/${unsigned%% *}/" "$installer" > "$temp/unsigned-installer"
(TARGET=darwin-amd64 DOWNLOAD_FIXTURE=$temp/unsigned \
  reject 'macOS code signature verification failed:' "$temp/unsigned-installer" --install-only)
test -z "$(ls -A "$HOME/.local/bin")"

TARGET=darwin-arm64
new_home mac-home
chmod +a 'everyone deny delete' "$HOME"
/bin/sh "$installer" --install-only
test -x "$HOME/.local/bin/ina"
chmod +a 'everyone allow add_file' "$HOME"
(NO_DOWNLOAD=yes reject 'HOME must be' "$installer" --install-only)
chmod -N "$HOME"

new_home symlink
ln -s "$temp" "$HOME/.local"
(NO_DOWNLOAD=yes reject 'Unsafe directory:' "$installer" --install-only)

new_home dangling
signed=$(awk '$2 == "ina-darwin-arm64" { print $1 }' "$DOWNLOADS/SHA256SUMS")
mkdir -p "$HOME/.local/bin"
ln -s "$temp/absent" "$HOME/.local/bin/ina"
(NO_DOWNLOAD=yes reject 'Unsafe existing file:' "$installer" --install-only)
test -L "$HOME/.local/bin/ina"
unlink "$HOME/.local/bin/ina"
ln -s "$temp/absent" "$HOME/.local/bin/ina-$signed"
(NO_DOWNLOAD=yes reject 'Unsafe existing file:' "$installer" --install-only)
test ! -e "$HOME/.local/bin/ina"

new_home unsupported
(TARGET=darwin-unsupported NO_DOWNLOAD=yes reject 'Unsupported platform:' "$installer" --install-only)
test ! -e "$HOME/.local"

new_home interactive
case $(/usr/bin/uname -m) in
  arm64) TARGET=darwin-arm64 ;;
  x86_64) TARGET=darwin-amd64 ;;
  *) exit 1 ;;
esac
(
  cd "$temp"
  # shellcheck disable=SC2016
  EVENT_EXIT=28 /usr/bin/script -q /dev/null /bin/sh -c 'cat "$1" | /bin/sh' installer "$installer"
) </dev/null > "$temp/tty-output"
grep -F "fixture args=[start] cwd=$temp tty=true" "$temp/tty-output"
if [ -z "${INITIAL_INSTALLER_TEMPLATE:-}" ]; then
  expect_event install
fi

# Build a second release with distinct bytes, using the same fixture key.
cp -R "$DOWNLOADS" "$temp/release-1"
cp "$template" "$temp/scripts/install.sh.in"
sed 's/fixture args=/release 2 fixture args=/' "$temp/cmd/ina/main.go" > "$temp/release-2.go"
mv "$temp/release-2.go" "$temp/cmd/ina/main.go"
INA_RELEASE_KEY="$temp/test.pem" sh "$temp/scripts/build-client.sh"
first=$temp/release-1

for TARGET in darwin-arm64 linux-amd64; do
  old_hash=$(awk -v file="ina-$TARGET" '$2 == file { print $1 }' "$first/SHA256SUMS")
  new_hash=$(awk -v file="ina-$TARGET" '$2 == file { print $1 }' "$DOWNLOADS/SHA256SUMS")
  test "$old_hash" != "$new_hash"
  new_home "upgrade-$TARGET"
  bin=$HOME/.local/bin

  printf '\n$ release 1 installer --install-only (%s)\n' "$TARGET"
  DOWNLOADS=$first /bin/sh "$first/install.sh" --install-only
  if [ -z "${INITIAL_INSTALLER_TEMPLATE:-}" ]; then
    expect_event install
  fi
  test "$bin/ina" -ef "$bin/ina-$old_hash"
  printf '$ release 2 installer --install-only (%s)\n' "$TARGET"
  CHECK_LOCK=yes EVENT_EXIT=7 /bin/sh "$installer" --install-only
  expect_event upgrade
  test "$bin/ina" -ef "$bin/ina-$new_hash"
  cmp "$bin/ina" "$DOWNLOADS/ina-$TARGET"
  cmp "$bin/ina-$old_hash" "$first/ina-$TARGET"
  printf 'ina points to release 2; release 1 is intact\n'
  NO_DOWNLOAD=yes /bin/sh "$installer" --install-only
  expect_event reinstall
  test "$bin/ina" -ef "$bin/ina-$new_hash"
done

TARGET=darwin-arm64
new_home unrelated
mkdir -p "$HOME/.local/bin"
cp "$temp/different" "$HOME/.local/bin/ina"
chmod 500 "$HOME/.local/bin/ina"
(NO_DOWNLOAD=yes reject 'No matching versioned hard link:' "$installer" --install-only)
cmp "$HOME/.local/bin/ina" "$temp/different"

old_hash=$(awk '$2 == "ina-darwin-arm64" { print $1 }' "$first/SHA256SUMS")
new_hash=$(awk '$2 == "ina-darwin-arm64" { print $1 }' "$DOWNLOADS/SHA256SUMS")
new_home rollback
bin=$HOME/.local/bin
DOWNLOADS=$first /bin/sh "$first/install.sh" --install-only
(DOWNLOAD_FIXTURE=$first/ina-$TARGET reject 'SHA-256 mismatch:' "$installer" --install-only)
test "$bin/ina" -ef "$bin/ina-$old_hash"
test ! -e "$bin/ina-$new_hash"
(FAIL_PUBLISH=yes reject 'Could not replace the ina entry point' "$installer" --install-only)
test "$bin/ina" -ef "$bin/ina-$old_hash"
cmp "$bin/ina-$old_hash" "$first/ina-$TARGET"
NO_DOWNLOAD=yes /bin/sh "$installer" --install-only
test "$bin/ina" -ef "$bin/ina-$new_hash"

new_home changed-during-download
bin=$HOME/.local/bin
DOWNLOADS=$first /bin/sh "$first/install.sh" --install-only
(CHANGE_ENTRY=yes reject 'Ina entry point changed during install:' "$installer" --install-only)
test "$bin/ina" -ef "$bin/ina-$old_hash"

for invalid in missing copy symlink writable acl; do
  new_home "untrusted-$invalid"
  bin=$HOME/.local/bin
  DOWNLOADS=$first /bin/sh "$first/install.sh" --install-only
  old=$bin/ina-$old_hash
  message='Unsafe existing file:'
  case $invalid in
    missing) unlink "$old"; message='No matching versioned hard link:' ;;
    copy) unlink "$old"; cp "$bin/ina" "$old"; message='No matching versioned hard link:' ;;
    symlink) unlink "$old"; ln -s ina "$old" ;;
    writable) chmod 520 "$bin/ina" ;;
    acl) chmod +a 'everyone allow write' "$bin/ina" ;;
  esac
  (NO_DOWNLOAD=yes reject "$message" "$installer" --install-only)
  cmp "$bin/ina" "$first/ina-$TARGET"
  test ! -e "$bin/ina-$new_hash"
done

new_home concurrent
bin=$HOME/.local/bin
DOWNLOADS=$first /bin/sh "$first/install.sh" --install-only
if [ -z "${INITIAL_INSTALLER_TEMPLATE:-}" ]; then
  expect_event install
fi
DOWNLOAD_LOG=$temp/download-log /bin/sh "$installer" --install-only &
first_pid=$!
DOWNLOAD_LOG=$temp/download-log /bin/sh "$installer" --install-only &
second_pid=$!
wait "$first_pid"
wait "$second_pid"
test "$(cat "$temp/download-log")" = "$TARGET"
test "$bin/ina" -ef "$bin/ina-$new_hash"
cmp "$bin/ina-$old_hash" "$first/ina-$TARGET"
test -z "$(find "$bin" -name '.ina-install.*' -print)"
tries=0
while [ "$(grep -c . "$HOME/events" 2>/dev/null || :)" != 2 ] && [ "$tries" -lt 100 ]; do
  sleep 0.02
  tries=$((tries+1))
done
test "$(sort "$HOME/events")" = '{"platform":"darwin-arm64","event":"reinstall"}
{"platform":"darwin-arm64","event":"upgrade"}'
test ! -e "$temp/rejected"
printf 'Offline installer tests passed\n'
