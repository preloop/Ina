# Inventory contract v1.1

This is a self-reported inventory of records, not verification of execution, publication, deployed artifacts or the truth of declarations. Don't put confidential material into evidence files. No command reads Git history, opens repository configuration for an assistant, or executes a project script. Revision and dirty state default to unknown. On one root, optionally declare `--revision` (40 or 64 lowercase hex characters) and `--dirty yes|no|unknown`. The local project number maps to plan order, not a persistent identifier. Retain the scope mapping separately. Never compare unrelated roots.

Discovery skips hidden, vendor, dependency and selected system directories, symlink entries and Git file markers (including submodules and worktrees). Pass a submodule explicitly. Nested Git roots are independent. Resolved duplicate roots are counted once. Work only with stable trees and trusted local cache/output parents. Don't use a shared writable cache or concurrently mutate directories.

**Scope change from v1:** the offline evaluator now checks the exact additional lock, workflow and policy paths below, not just root files. It does not enumerate directories, follow includes or search arbitrary packages. Existing identifiers retain their meanings. Re-evaluate the same snapshot with v1.1 before comparing results: a new path may add evidence or block evaluation.

## Records

Paths are relative to the selected root. Only regular, singly linked files with non-whitespace content count. Limit 1 MiB per file. No symlinks in any evidence path. A `.git` marker (file, directory or link) at any intermediate directory blocks reading below it. Unsafe paths mark evaluation incomplete even if another path has valid evidence. Missing paths do not. Evidence IDs use fixed positions, never the number of matches. Hash the exact bytes with SHA-256. No excerpts. Use ASCII declarations with LF terminators.

| ID | Files in order | Pass means |
| --- | --- | --- |
| lock | See path matrix below | At least one dependency record. Does not establish completeness or version locking across packages. `--dependency-free` is an explicit operator exclusion. |
| ci | `ci-1` `.gitlab-ci.yml`, `ci-2` `ina-ci.txt`, `ci-3` `.github/workflows/ci.yml`, `ci-4` `.github/workflows/ci.yaml`, `ci-5` `.github/workflows/test.yml` | At least one configuration plus the exact pass declaration below. No YAML execution or semantic analysis. |
| policy | `policy-1` `SECURITY.md`, `policy-2` `.github/SECURITY.md`, `policy-3` `docs/SECURITY.md` | Policy file presence only; confirm content and publication separately. |
| provenance | `provenance-1` `ina-provenance.txt` | Two lines: `revision ` plus source hex ID and `artifact-sha256 ` plus 64 lowercase hex digits. Does not authenticate the link. |
| restore | `restore-1` `ina-restore.txt` | UTC rehearsal date `YYYY-MM-DD` from today through 90 days ago. Older fails; future or malformed is unknown. |

Append the filename to the column directory to locate each lock record. For example, `lock-17` is `backend/package-lock.json`.

| Filename | Root | `cli/` | `backend/` | `frontend/` |
| --- | --- | --- | --- | --- |
| `go.sum` | `lock-1` | `lock-8` | `lock-15` | `lock-22` |
| `Cargo.lock` | `lock-2` | `lock-9` | `lock-16` | `lock-23` |
| `package-lock.json` | `lock-3` | `lock-10` | `lock-17` | `lock-24` |
| `yarn.lock` | `lock-4` | `lock-11` | `lock-18` | `lock-25` |
| `pnpm-lock.yaml` | `lock-5` | `lock-12` | `lock-19` | `lock-26` |
| `poetry.lock` | `lock-6` | `lock-13` | `lock-20` | `lock-27` |
| `uv.lock` | `lock-7` | `lock-14` | `lock-21` | `lock-28` |

Configuration alone leaves execution unknown, even with multiple workflow files. After confirming that checks were configured and passed for the snapshot, put exactly these two lines (including the final LF) in root `ina-ci.txt`:

```text
checks-configured
pass
```

If checks failed, write `fail` on its own line instead. A `fail` line in this record overrides success even without configuration or when another path is unsafe. Resolve failed checks before recording a new outcome. If the result is unknown, omit the declaration. A pass without configuration or a malformed declaration without a failure remains unknown.

Treat unavailable evidence as unknown. Unreadable/unsafe files also mark the evaluation incomplete. Recompute `Applicable` from non-excluded results, `Verified` as passes/applicable and `Coverage` as (passes + failures)/applicable rounded to one decimal percent. Empty denominator: no score. Mandatory non-passes except justified exclusions and incomplete evaluations block a positive conclusion. `Complete` describes processing, not a clean result. Missing/expired pack: no scored results. No probability or assurance. Agent suggestions never enter totals.

Exit 0: processed without recorded failures (inspect blockers); 1: recorded failure; 2: invalid plan, consent or import; 3: incomplete; 4: PDF failed, HTML/JSON retained; 5: other report write failure. Highest applicable code wins. Each run has a new 0700 directory and atomically renamed 0600 files. The PDF uses built-in Courier and Helvetica Bold, 84 columns and at most 40 body lines per US Letter page, no renderer, scripts or external resources.

## Review options

`doctor` only looks for executables and a version hint in the resolved installation path. It never runs even a version command. Unknown versions, missing credentials and unsupported isolation never cause provider switching. Neither stock Codex nor Claude Code has demonstrated a credential-free, configuration-free, enforceable mode here. No live parity or upstream regression is claimed. The neutral fixture in `internal/agent/testdata` exercises the citation contract, not those products.

For offline exchange:

```sh
ina scan testdata/incomplete --offline --export-review --yes --agent none --data local --budget 0
```

Inspect `project-1/review-request.json` before deciding whether to give it to another tool. Only schema, control/status/evidence IDs and allowed actions leave the report. An external assistant may charge or send data elsewhere; that manual step is outside Ina. Return a JSON array with up to five distinct suggestions (4096 bytes total). For example:

```sh
printf '%s\n' '[{"Control":"ci","Evidence":"ci-1","Action":"confirm-scope"}]' | ina scan testdata/incomplete --offline --import-review --yes --agent none --data local --budget 0
```

Responses must reference existing control/evidence pairs and an allowed action. No free text, additional fields or permissions. Re-scan the same unchanged input: IDs indicate file slots, not proof of freshness. Rejected imports do not discard deterministic results.

macOS only: an operator-provided trusted **standalone** executable named `ina-review` outside Git can implement this same stdin/stdout protocol. Supply `--agent local --data summary --budget 1 --reviewer ABSOLUTE_PATH --sha256 EXPECTED_DIGEST` on a single root. Use an independently verified digest. No executable/model supplied. The verified copy runs once in an empty working directory with fresh HOME and TMPDIR under a deny-default macOS sandbox. Only system runtime files and the executable are readable apart from root directory listing; no network, writes, child tools or MCP. Ten second invocation timeout; stderr discarded. No memory quota; do not use untrusted binaries. Missing sandbox, Linux, unsupported runtime requirements, invalid output or timeout fall back to inventory. No remote inference path.

## Distribution and privacy

Baseline and trust list are embedded. Keys for this preview were generated in memory and discarded; **no signing authority retained**. A new review/build is required for operational key provisioning, rotation and revocation. Active and revoked Ed25519 public keys are build inputs; revocation wins. Signed bytes are compact Go `encoding/json` for the typed `Manifest` in field order; `Digest` is lowercase SHA-256 of similarly encoded `Rules`. The envelope includes the full declarative pack, not a second download. Schema 1 requires five ordered IDs; only mandatory flags and printable next steps vary. No executable extensions. Public key and signature bytes use base64.

Default and `--offline`: zero requests, freshness unknown. Only explicit `--refresh HTTPS_URL` allows a static GET (no redirects, credentials or query, no proxy, 64 KiB cap, ten seconds, digest validator). No service configured. Use only a trusted static distribution location. A cache lock and attempt stamp limit checks to once per 24 hours, including failures. Only a strictly newer valid unexpired snapshot replaces local state. Unknown freshness on failed or throttled checks. `--pin N` requires the current local version, not a downgrade. Damaged cache fails closed; deleting the cache loses its high-water mark. No remote revocation while offline. No source, project identity or report is transmitted.

The separate shell installer records aggregate delivery counts and optional installation reports as described under [build and check offline](client.md#build-and-check-offline). For offline scans, `telemetry on|off|status` controls a local preference only; no events, queues, analytics, fingerprint or hosted spend even when enabled. Opt-out removes the preference. Any future collection requires fresh consent, seven-day raw deletion, aggregate-only retention thereafter and consent/sample context. A static host can see IP, timing and request metadata: restrict operator access, disable tracking and minimize/delete connection logs within seven days. No such host operated here. Budget at most one 64 KiB payload per opted-in cache per day plus protocol overhead, signing, support and log handling; delivery counts cannot establish report completion. No release, signed builds, third-party license clearance, outside interviews or real-world acceptance claimed.
