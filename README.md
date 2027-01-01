# Ina

Ina is a command-line tool that checks source repositories for evidence of
security controls and writes private reports on your machine. It records what
it found, what failed and what it could not determine. It is written in Go
with the standard library only.

The CLI is open source under the [Apache License 2.0](LICENSE). This
repository holds the CLI, its control packs and its test fixtures. The hosted
service at [ina.sh](https://ina.sh) is a separate program. It is not open
source and not part of this repository. Ina and Preloop share ownership.

The current version is a beta. Commands and report formats can change.

## Install

Supported systems are macOS on Apple Silicon and Intel, and Linux on amd64.
Read [the installer](https://ina.sh/install.sh) before you run it.

```sh
curl -fsSL https://ina.sh/install.sh | sh -s -- --install-only
~/.local/bin/ina --version
```

Or build the CLI from source with Go 1.26 or newer. There are no third-party
modules.

```sh
go install ina.sh/ina/cmd/ina@latest
```

That is a local build without a release signature, and the installer does not
upgrade it. The rest of this section is about the installer and the release
binaries.

The installer checks the binary against a SHA-256 digest embedded in the
script. That trusts the script as delivered over HTTPS. After a successful
install it reports the platform and the action (install, upgrade or reinstall)
to ina.sh. Set `INA_NO_TELEMETRY=1` or `DO_NOT_TRACK=1` on the shell that runs
the script to skip the report. macOS builds are ad hoc signed and are not
notarized by Apple.

### Verify

Each release has a manifest, `SHA256SUMS`, signed with an Ed25519 release key.
The [source repository](https://github.com/preloop/Ina) and [ina.sh](https://ina.sh)
are two channels. Get the fingerprint from the repository and download
`public.pem` and the release files from ina.sh.

```sh
for file in public.pem SHA256SUMS SHA256SUMS.sig ina-linux-amd64; do
  curl -fsSO "https://ina.sh/downloads/$file"
done
```

Compute the SHA-256 fingerprint of the DER-encoded SubjectPublicKeyInfo.

```sh
openssl pkey -pubin -in public.pem -outform DER | shasum -a 256
```

The output hash must match the release key fingerprint below.

```text
fb3a005958d1365d1eb316a63e4ce74c27f09078e7d55265361b00d6a428e3b7
```

If the fingerprint differs, stop. Once it matches, verify the signature and
the binary digest.

```sh
openssl pkeyutl -verify -rawin -pubin -inkey public.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
grep ' ina-linux-amd64$' SHA256SUMS | shasum -a 256 -c -
```

This needs OpenSSL 3 or later. [Client source](docs/client.md) describes how
to rebuild the Linux binary and compare digests.

### Build from source

With Go 1.26.1 and a checkout of this repository:

```sh
go build -o "$HOME/.local/bin/ina" ./cmd/ina
```

## Commands

Run `ina --help` for the full list.

| Command | Purpose | Guide |
| --- | --- | --- |
| `ina start` | Review local Git projects interactively | [Local models](docs/compatibility.md) |
| `ina scan`, `ina compare` | Write an evidence report for a checkout and compare two reports | [CLI examples](docs/free-cli.md), [inventory](docs/inventory.md) |
| `ina ci` | Gate a CI job on the same evidence, offline | [CI integration](docs/ci.md) |
| `ina agents` | Check coding agent settings and instructions | [Agent checks](docs/agents.md) |
| `ina controls`, `ina catalog` | Evaluate a control file and print the control catalog | [Control format](docs/control-v2.md), [catalog](docs/catalog.md) |
| `ina readiness` | Keep a SOC 2 readiness worksheet and prepare a reviewer package | [Readiness](docs/readiness.md) |
| `ina pentest` | Review your own application with rules, models you choose and a few probes of a loopback instance, and count how models do on synthetic programs | [Assessment](docs/pentest.md), [benchmark](docs/benchmark.md) |
| `ina engagement` | Record an outside assessment, its signed findings and their retest | [Outside reviewers](docs/engagements.md) |
| `ina governance` | Compare recorded agent decisions with a declared policy | [Governance](docs/governance.md) |
| `ina evidence` | Turn a test record into a page for buyers | [Buyer report](docs/buyer.md) |
| `ina verify` | Verify a signed receipt from the hosted service offline | [Receipts](docs/free-cli.md#verify-a-hosted-report) |

A first run on the synthetic fixtures:

```sh
ina scan testdata/incomplete --offline --yes --agent none --data local --budget 0
ina ci testdata/incomplete --markdown
```

The second command exits with 6 because the fixture lacks required evidence.

## What stays local

Reports are written to private directories on your machine. The CLI sends no
telemetry. The full-screen `ina start` wizard looks for model servers on this
machine without asking: it reads the process list and asks loopback ports for a
model list. Every other network use needs an
option or an answer from you:

- `ina start` can publish one review to ina.sh. It shows the exact upload
  first and the default answer is no.
- `ina start` can rank fixes with a local model server, a remote one that you
  name, or with Claude Code. It sends control identifiers and states.
  Claude Code uses your account and can cost money.
- `ina pentest --agent local` sends source excerpts to a model on this
  machine, or to a remote server that you name, after a typed confirmation.
  `--reviewer` can add the installed Claude Code or Codex, or an
  OpenAI-compatible endpoint. Each asks on every run and names the host that
  receives the excerpts. `--yes` does not answer that.
- Both can look up model sizes at ollama.com, have Ollama download a model, or
  run the official Ollama installer. Each asks first and defaults to no.
- `ina pentest --dynamic` sends GET requests to a loopback address.
- `ina scan --refresh URL` downloads a signed control pack.
- `ina agents --scorecard REPOSITORY --network` runs an optional scanner that
  uses the network.

## Limits

- Results describe records in a checkout at one time. They do not show that a
  control works in production.
- Results are first-party. They are not an independent audit, a penetration
  test or a SOC 2 examination.
- Unknown means that the evidence was missing or could not be read. It is
  never counted as a pass.
- Model output is a suggestion. It can be wrong and never changes a control
  state in a scan.
- Released builds of `ina pentest` assess loopback targets only.

## Contributing and security reports

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

[Apache License 2.0](LICENSE). [NOTICE](NOTICE) has attributions and
[client source](docs/client.md) lists what the license covers.
The release downloads include [license notices for the CLI binaries](https://ina.sh/downloads/NOTICES.txt).
