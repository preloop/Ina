#!/bin/sh
# Exercise both shipped shell blocks with a disposable key and local downloads.
set -eu
cd "$(dirname "$0")/.."
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
sed -n '/^      run: |$/,$ { /^        /s/^        //p; }' action.yml > "$work/action"
sed -n '/^    - |$/,$ { /^      /s/^      //p; }' ci/gitlab.yml > "$work/gitlab"
tail -n +3 "$work/gitlab" | cmp - "$work/action"
cd "$work"
export FIXTURES="$PWD" INA_ROOT="$PWD/checkout" CI_PROJECT_DIR="$PWD/checkout"
INA_REVISION=$(printf '%040d' 1)
export INA_REVISION CI_COMMIT_SHA="$INA_REVISION"
mkdir checkout bin
cat > bin/curl <<'SH'
#!/bin/sh
set -eu
while [ "$1" != -o ]; do shift; done
[ "$3" = "https://ina.sh/downloads/$2" ]
cp "$FIXTURES/$2" "$2"
SH
cat > bin/uname <<'SH'
#!/bin/sh
case "$1" in -s) echo Linux ;; -m) echo x86_64 ;; *) exit 1 ;; esac
SH
chmod 700 bin/*
export PATH="$PWD/bin:$PATH"
cat > ina-linux-amd64 <<'SH'
#!/bin/sh
set -eu
[ "$1" = ci ] && [ "$2" = "$FIXTURES/checkout" ] && [ "$3" = --revision ] &&
  [ "$4" = "$INA_REVISION" ] && [ "$5" = --out ] && [ "$6" = "$PWD" ] &&
  [ "$7" = --markdown ] || exit 99
touch "$FIXTURES/ran"
echo '### Synthetic inventory'
exit 6
SH
openssl genpkey -algorithm Ed25519 -out fixture.pem
openssl pkey -in fixture.pem -pubout -out public.pem
digest() { shasum -a 256 "$1" | cut -d ' ' -f1; }
INA_KEY_SHA256=$(digest public.pem)
INA_BINARY_SHA256=$(digest ina-linux-amd64)
export INA_KEY_SHA256 INA_BINARY_SHA256
sign() {
  openssl pkeyutl -sign -inkey fixture.pem -rawin -in SHA256SUMS -out SHA256SUMS.sig
}
check() {
  rm -f ran
  status=0
  "$1" "$2" > output 2>&1 || status=$?
  [ "$status" = "$3" ] || { echo "$2 returned $status, expected $3" >&2; exit 1; }
  if [ "$3" = 6 ]; then
    test -f ran
    grep -q '^### Synthetic inventory' output
  else
    test ! -f ran
  fi
}
reject() {
  check bash action 2
  check sh gitlab 2
}
shasum -a 256 ina-linux-amd64 > SHA256SUMS
sign
check bash action 6
check sh gitlab 6
INA_KEY_SHA256="$INA_BINARY_SHA256" reject
INA_BINARY_SHA256="$INA_KEY_SHA256" reject
INA_BINARY_SHA256='' reject
cp SHA256SUMS original
printf x >> SHA256SUMS
reject
mv original SHA256SUMS
printf x >> ina-linux-amd64
reject
shasum -a 256 ina-linux-amd64 ina-linux-amd64 > SHA256SUMS
INA_BINARY_SHA256=$(digest ina-linux-amd64)
sign
reject
echo 'Both gates preserved the CI result and rejected invalid release inputs.'
