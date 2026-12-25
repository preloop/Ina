# Ina CLI public beta

Ina inventories declared evidence in a checkout and writes a private HTML, PDF and JSON report. Use it before and after a change to see which records appeared, changed or went missing. Inventory v1.1 reads fixed paths at the root and selected lockfiles in `cli/`, `backend/` and `frontend/`, workflows in `.github/workflows/` and policies in `.github/` and `docs/`. It does not search recursively or execute repository code. Re-scan both revisions with the same evaluator.

Build the CLI from a trusted checkout of Ina with Go 1.26 and the standard library:

```sh
go build -o "${TMPDIR:-/tmp}/ina" ./cmd/ina
"${TMPDIR:-/tmp}/ina" --version
"${TMPDIR:-/tmp}/ina" --help
```

The other examples assume the resulting `ina` binary is on your `PATH`.

## Scan Preloop and compare revisions

Point Ina at the intended repository root. For a project with several Git checkouts or worktrees, scan each intended root in the same position in both runs. The scope label is positional, so confirm that the manifests are from the same project.

```sh
ina scan ../preloop --plan
ina scan ../preloop --offline --yes --agent none --data local --budget 0
```

Open `index.html` in the printed run directory. Keep `project-1/manifest.json` from each run and compare the baseline and candidate:

```sh
ina compare baseline/manifest.json candidate/manifest.json
```

To try the diff with checked-in synthetic evidence, run the following from the Ina checkout. Both scans label their single scope as `project-1`. The diff reports the new CI failure and exits `1`.

```sh
before="$(mktemp -d "${TMPDIR:-/tmp}/ina-before.XXXXXX")"
after="$(mktemp -d "${TMPDIR:-/tmp}/ina-after.XXXXXX")"
ina scan testdata/incomplete --offline --yes --agent none --data local --budget 0 --out "$before"
ina scan testdata/contradictory --offline --yes --agent none --data local --budget 0 --out "$after" || test "$?" -eq 1
ina compare "$before"/ina-*/project-1/manifest.json "$after"/ina-*/project-1/manifest.json
```

| Exit | Meaning |
| --- | --- |
| 0 | Comparable inventories without a regression. Improvements and evidence changes can still appear. |
| 1 | At least one regression. A pass was lost, a failure or exclusion appeared, or lifting an exclusion left a mandatory control unknown. |
| 2 | Invalid argument or manifest. |
| 3 | At least one inventory is incomplete, or scope, evaluator, pack or mandatory flags differ. |

Compare checks control states and evidence IDs with their fingerprints. It skips timestamps, operator annotations and advisory suggestions. A changed fingerprint means the recognized record changed. The command cannot establish repository identity, the authenticity of a local manifest or the meaning of its edits. Standard `scan` retains its existing exit codes.

## Gate a GitHub Actions job

Use the following step in a job that already has the project checkout and a trusted Ina beta binary on `PATH`. GitHub Actions treats every nonzero exit as a job failure.

```yaml
- name: Gate on local Ina evidence
  shell: bash
  run: |
    report_dir="$(mktemp -d "$RUNNER_TEMP/ina.XXXXXX")"
    ina ci "$GITHUB_WORKSPACE" --out "$report_dir" --revision "$GITHUB_SHA"
```

`ina ci ROOT` selects one explicit root and uses the same inventory as `scan`, with offline, no-agent policy. It writes the report even when the evidence gate fails, provided the output is writable. `--out` takes an existing directory outside all checkouts. Reports can include evidence fingerprints and operator-supplied revision information. Keep the output private.

| Exit | Meaning |
| --- | --- |
| 0 | Complete run with no failed control or unknown mandatory control. Optional unknowns and deliberate exclusions are allowed. |
| 1 | A recorded control failure, including failures on optional controls. |
| 2 | Invalid arguments, root or output setup. |
| 3 | Evaluation incomplete, for example when a recognized file was unsafe to read or the selected pack could not be loaded. |
| 4 | PDF output failed. |
| 5 | Other report output failed. |
| 6 | One or more mandatory controls are unknown. |

Output failures take priority, followed by incomplete evaluation, recorded failure and mandatory unknown. Revision and dirty flags are declarations. On a pull request, confirm that the reported revision names the commit you checked out.

The baseline requires dependency, CI and provenance evidence. It recognizes lockfiles such as `poetry.lock` and `uv.lock`, and the two-line revision and artifact digest declaration in `ina-provenance.txt`. A CI pass requires `.gitlab-ci.yml` or a recognized GitHub workflow (`ci.yml`, `ci.yaml` or `test.yml`) plus the recorded pass in root `ina-ci.txt`. Configuration alone leaves execution unknown. Use evidence from the intended pipeline and build. [Inventory contract](inventory.md#records)

## Verify a hosted report

For a project with signed receipts, save `/api/v1/projects/SLUG/receipt.json` locally. Get Ina's Ed25519 public key from a separately trusted channel and pin it locally. The service publishes the current key at `/api/v1/public-key.pem` for identification and rotation. Obtain an authenticated key or fingerprint before relying on a verification result.

```sh
ina verify receipt.json public-key.pem
```

Exit `0` means the supplied key verified the original report bytes and Ina recognized the report format. Exit `1` means the signature did not verify. Exit `2` means the input, key, envelope or report format was invalid. The output shows the signed repository, revision, branch, check time, counts and payload SHA-256. Match those fields to the report you expected and check the age for your use. Offline verification has no live key revocation, project status or freshness check. A valid signature can accompany failed or unknown controls.

## Share evidence counts or link a hosted badge

For a local report, open the sharing page and select `manifest.json` to preview passed, failed, unknown and excluded counts. The page reads the file in your browser and puts only the four counts in the optional share link. These counts are self-reported. [Share local counts](https://ina.sh/share)

For a hosted project with a badge, put the following Markdown in a README and replace `SLUG` with the hosted project's slug. The badge expires as evidence ages. The linked report gives readers the scope and recorded checks. A viewer loading the badge image contacts Ina.

```markdown
[![Ina public evidence](https://ina.sh/api/v1/projects/SLUG/badge.svg)](https://ina.sh/p/SLUG)
```

The CLI does not open these URLs or send telemetry. The existing `scan --refresh HTTPS_URL` flag explicitly opts in to a signed pack update check.

## Review evidence with your own offline assistant

```sh
ina scan ../preloop --offline --yes --agent none --data local --budget 0 --export-review
```

In `project-1`, inspect `review-prompt.txt`. Give the file to your assistant in an offline session using its file input. The prompt contains fixed instructions, control states, evidence IDs and permitted follow-up actions. It includes no file paths, digests, repository text, secrets or tool requests. The machine-readable `review-request.json` remains available for existing workflows. Ina does not invoke an assistant in this exchange.

Save the assistant's JSON response locally, then rescan the same unchanged input with the same options:

```sh
ina scan ../preloop --offline --yes --agent none --data local --budget 0 --import-review < review-response.json
```

Ina validates up to five distinct suggestions against the current control and evidence IDs and the allowed actions. Evidence IDs identify slots, so keep the input unchanged between runs. Suggestions appear as advisory follow-ups and do not affect control status or scoring. If the assistant returns an empty array, skip import.
