# Ina client source

The public home is [preloop/Ina](https://github.com/preloop/Ina). The Go module remains `ina.sh/ina`.

The Apache-2.0 work consists of the following files and directory trees.
All paths are relative to the source root. The hosted service at ina.sh is a
separate program. Its source and its site are outside this grant.

- `LICENSE`, `NOTICE`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `go.mod`,
  `action.yml`, `ci/gitlab.yml`, `.github/workflows/ci.yml`, `.gitattributes`
  and `.gitignore`.
- Under `scripts/`, the files `build-client.sh`, `install.sh.in`, `test-ci.sh`
  and `test-installer.sh`.
- Under `cmd/`, the commands `ina`, `ina-assess`, `ina-assurance`, `ina-evidence`,
  `ina-readiness`, `ina-weekly` and `ina-weekly-review`.
- Under `internal/`, the packages `advisor`, `agent`, `agentcfg`, `assurance`,
  `buyer`, `catalog`, `control`, `controlv2`, `engagement`, `evidencecmd`,
  `extfindings`, `governance`, `pack`, `pentest`, `plan`, `privacy`,
  `readiness`, `readinesscmd`, `readinesspkg`, `report`, `review` and
  `scanners`, including embedded files, templates and tests. None of them
  serves HTTP.
- `testdata/`, `docs/examples/` and the guides under `docs/` named
  `agents.md`, `buyer.md`, `catalog.md`, `ci.md`, `client.md`, `compatibility.md`,
  `control-v2.md`, `engagements.md`, `free-cli.md`, `governance.md`, `inventory.md`,
  `pentest.md`, `readiness.md`, `weekly.md` and `weekly-review.md`.
  The example reports are synthetic test fixtures.

## Build and check offline

Use a trusted source snapshot, Git for local fixture tests, and Go 1.26.1.
Only the Go standard library is needed. From the source root on macOS or Linux:

```sh
export GOPROXY=off GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=
go list -m all
go test -count=1 ./...
work=$(mktemp -d)
go build -trimpath -buildvcs=false -o "$work/ina" ./cmd/ina
"$work/ina" scan testdata/incomplete --offline --yes --agent none --data local --budget 0 --out "$work"
"$work/ina" ci testdata/incomplete --markdown --out "$work"
```

The last command returns 6. The fixture lacks mandatory evidence. Reports
stay in the private run directories. Local evaluation costs zero model calls.
The optional wizard can discover local models, download weights or request
inference with consent. Local inference consumes compute and power. External
ranking uses your account, may incur provider charges and requires approval
per run. Check quotas and prices before agreeing. The Claude Code budget
threshold is USD 0.05 per ranking. It cannot guarantee the final bill.

The CLI sends no telemetry. `ina telemetry off` removes a local preference.
For the separate installer set `INA_NO_TELEMETRY=1` or `DO_NOT_TRACK=1`
on the shell running the script to suppress the success event. The download
host can still count completed requests. The CI integrations skip the installer.

## Verify distribution files

See the [CI guide](ci.md) to authenticate a binary with an independently
pinned release key. To reproduce the Linux download, use the same build
environment as above and run the following from the reviewed source root.

```sh
GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -buildvcs=false -o "$work/ina-linux-amd64" ./cmd/ina
shasum -a 256 "$work/ina-linux-amd64"
```

Compare with the exact Linux entry in the verified manifest.

`scripts/build-client.sh` builds all release files into `dist/downloads/`: the
three binaries, `NOTICES.txt`, `SHA256SUMS`, its signature, the public key
and `install.sh`. The manifest covers the binaries and the notices file.
The build requires the Go toolchain's `LICENSE` at `$(go env GOROOT)/LICENSE`.
It needs macOS, for the Darwin code signatures, OpenSSL 3 or later and
`INA_RELEASE_KEY` with the path of an Ed25519 PEM file outside the checkout.
Use a disposable key to rehearse. `scripts/test-installer.sh` runs the build
and the installer against synthetic programs. Release builds set no linker
flags, so [remote targets](pentest.md#build-setting-for-remote-targets) stay off.

To check a
published control test record with the separately authenticated release
key, use the original bytes and OpenSSL 3 or later.

```sh
openssl pkeyutl -verify -rawin -pubin -inkey public.pem -in run.json -sigfile run.sig
```

This authenticates the record only. It cannot establish that the tests ran
or describe the current deployment. Hosted receipts use a different key.
See [offline receipt verification](free-cli.md#verify-a-hosted-report).

## Pack schema 1

Use `internal/pack/baseline.json` as a byte-level example. The embedded
`trust.json` supplies active and revoked Ed25519 public keys. Byte strings
use standard padded base64. The envelope is compact Go `encoding/json` of
`Manifest` followed by `Signature`. The signature covers the compact manifest
in field order (`Schema`, positive integer `Version`, `Expires` as RFC 3339,
`Digest`, `Rules`). The lowercase digest is SHA-256 over the similarly encoded
rules array. Use Go's default HTML escaping. Each rule contains `ID`, boolean
`Mandatory` and `Next` (1–140 printable ASCII characters). IDs in order are
`lock`, `ci`, `policy`, `provenance` and `restore`. Instructions are display
text only. The verifier rejects noncanonical envelopes apart from surrounding
whitespace, invalid signatures and revoked keys. The download limit is 64 KiB.

Offline selection uses the higher verified version from the embedded baseline
and local cache. An invalid cache, expired selection or mismatched `--pin`
stops evaluation. Freshness stays unknown offline. Only an explicit
`scan --refresh HTTPS_URL` can request a newer pack. A rejected update
leaves a valid unexpired selection in place with unknown freshness. Only a
strictly higher verified unexpired version replaces it. The cache is the
local record of progress. Deleting or restoring it can lose that history.
A clean runner starts at the embedded version. Offline checks cannot detect
later revocations or prove the local clock correct.
