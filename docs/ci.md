# Gate a checkout with Ina

Run `ina ci . --markdown` with a trusted CLI. It prints a Markdown preview to
stdout, evaluates one checkout offline and returns the gate status. The
default without `--markdown` is the detailed private transcript. Neither
mode posts a comment. Review the preview before copying it into a request.
It reveals evidence counts and individual control states.

## Set two pins once

Use Linux x86_64 with curl, OpenSSL 3+, awk and standard shell utilities.
Choose an approved release that supports `--markdown`. These integrations
are source templates. No registry account or write token is needed.

1. Authenticate the Ed25519 **release** public key separately from the
   download site. Do not use the receipt key or the pack keys.
2. With that trusted `public.pem` and the approved release's manifest,
   signature and binary in a clean directory, run the following. Check the
   revision with the release operator. A signature alone cannot establish
   that a release is current.

```sh
set -eu
openssl pkeyutl -verify -rawin -pubin -inkey public.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
awk '$2 == "ina-linux-amd64" { n++; print } END { if (n != 1) exit 1 }' SHA256SUMS > selected
awk 'length($1) != 64 || $1 ~ /[^0-9a-f]/ || $0 != $1 "  ina-linux-amd64" {exit 1}' selected
sha256sum -c selected
sha256sum public.pem ina-linux-amd64
```

3. Save the two lowercase digests in trusted repository or project CI
   variables named `INA_KEY_SHA256` and `INA_BINARY_SHA256`, respectively.
   They are public pins. Review changes to the pins, workflow and template.
   Use isolated runners and keep privileged credentials out of these jobs.

The examples use the current HTTPS download endpoint. Both templates check
the key file against the pin, verify the signature over the exact manifest,
require exactly one matching Linux line and verify the downloaded bytes
before execution. A changed binary, stale mirror or key rotation fails
closed. Repeat the verification before updating pins. The site can count
downloads. Installation sends no event and never pipes a script to a shell.

## GitHub Actions

Use the root action from [preloop/Ina](https://github.com/preloop/Ina).
Save as `.github/workflows/ci.yml`. The example pins the action to a
reviewed public commit and checkout to v4.2.2. The action and the CLI have
separate pins.

```yaml
name: Ina
on: pull_request
permissions:
  contents: read
jobs:
  evidence:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683
        with:
          persist-credentials: false
      - uses: preloop/Ina@bf63db9cb455c80857a3f38089a7bd30f5a3128c
        with:
          key-sha256: ${{ vars.INA_KEY_SHA256 }}
          binary-sha256: ${{ vars.INA_BINARY_SHA256 }}
```

To move to a newer commit, choose one from the
[history of `main`](https://github.com/preloop/Ina/commits/main) and read what
changed since your pin in a clone of the repository:

```sh
git diff bf63db9cb455c80857a3f38089a7bd30f5a3128c NEW_COMMIT -- action.yml ci/gitlab.yml
```

If you accept the changes, pin the full 40-character commit ID. Do not use a
branch or tag name, because it can move to code that you have not reviewed.

## GitLab CI

Copy `ci/gitlab.yml` from the reviewed GitHub revision to that path in your project. Include
it in `.gitlab-ci.yml`. Use a runner with the tools above or set the job
image as below. Keep the `test` stage if you declare custom stages.

```yaml
include:
  - local: /ci/gitlab.yml

ina-evidence:
  image: golang:1.26.1-bookworm
```

Review pipeline and template changes before relying on results from proposed branches.

## Read the result

Both jobs print the preview to the job log and remove the temporary CLI,
empty initial cache and private reports on exit. No artifact or comment is
uploaded. The declared revision comes from the runner. Confirm it matches
the checkout. Ina checks first-party declarations at fixed paths and
doesn't execute repository scripts, invoke models or verify deployments.

| Exit | Meaning |
| --- | --- |
| 0 | Evaluation complete, no failures or mandatory unknowns. Optional unknowns and deliberate exclusions remain visible. |
| 1 | At least one recorded failure, including optional controls. |
| 2 | Invalid arguments, inaccessible root or setup problem. Templates also use 2 for installation errors. |
| 3 | Incomplete evaluation, including unsafe input or an unavailable pack. |
| 4 | PDF output failed. |
| 5 | Other report or Markdown output failed. |
| 6 | Mandatory evidence unknown. |

Output errors take precedence over incomplete evaluation, then failure,
then mandatory unknown. Setup may stop before a summary exists. Keep
nonzero results as job failures. For a local private report use
`--out DIR` with an existing directory outside all checkouts.

The baseline expects a recognized lockfile, CI configuration plus a recorded
outcome in `ina-ci.txt`, and revision and artifact evidence in
`ina-provenance.txt`. A workflow alone leaves the CI outcome unknown.
Record actual outcomes from the intended build. To try the failure path
from the Ina source root, run `ina ci testdata/incomplete --markdown`
and expect exit 6. Run `scripts/test-ci.sh` for offline installer checks
with a disposable key and synthetic downloads.
