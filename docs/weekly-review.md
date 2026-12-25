# Weekly review

Build the standalone command with `go build ./cmd/ina-weekly-review` and
pass a saved weekly engine result on standard input.

```sh
./ina-weekly-review < current.json
./ina-weekly-review -previous previous.json < current.json
```

The command reads local snapshots and writes a single JSON report to stdout.
It uses the timestamps in those files and performs no tracker writes or
dispatch. Invalid input exits with an error on stderr and empty stdout.

Each snapshot has exactly the fields `service`, `week`, `as_of`,
`artifact_verified`, and `controls`. Each control has exactly `id` and
`status`, with status one of `met`, `exception`, `unknown`, or `stale`.
Service and control identifiers match `[a-z][a-z0-9_-]{0,63}`. The week is a
Monday in `YYYY-MM-DD` format and `as_of` is a UTC RFC3339 timestamp ending
in `Z`. Control IDs must be unique. A comparison requires the same service,
an earlier `as_of`, and a previous week no later than the current week.

## Counts and coverage

`counts` counts the current controls by status. A control is covered when
its status is `met` or `exception`. Coverage measures whether evidence gave
a conclusive result, including a failed control.

With a previous snapshot, both covered counts use the union of control IDs as
their denominator. A removed control stays in the denominator and contributes
zero to the current covered count. A new control contributes zero to the
previous covered count. For example, if the previous snapshot covers two
controls and the current snapshot covers one retained control and one new
control, both have coverage of 2 out of 3. The added and removed IDs appear
under `new_controls` and `removed_controls`. For an initial review, the
denominator is the current control count, both change lists are empty, and
`previous_covered` is omitted.

## Remediation and reassessment

Every current or previous exception produces one draft keyed by
`service:control_id`. Repeated reviews and recurring exceptions use the same
key. Current exceptions have state `open`. A previous exception now marked
`met`, `unknown`, or `stale`, or missing from the current snapshot, stays
visible as `pending_reassessment`.

Only a `met` result from a later week with `artifact_verified: true` makes a
prior exception eligible for human closure review. The review does not
close findings. A human reviewer still needs the linked change and revision
identity to verify closure. The snapshots carry neither revision identity
nor tracker metadata such as owner or due date. Carry forward tracker
history separately if a finding needs to stay open beyond the two input
snapshots.

Evidence requests identify controls whose current status is `unknown` or
`stale`, or whose current entry is absent after appearing in the previous
snapshot. A regression records a loss of artifact verification, loss of a
`met` result, loss of coverage on a prior exception, or a confirmed
exception on a previously inconclusive control. A returning exception
after a `met` result appears as a regression and an open draft with the
original stable key.

The report includes at most one suggested improvement with a rationale,
an offline test, and the expected result. The first applicable priority is
artifact verification, then an evidence request, then a current exception.
Control lists are sorted by ID. The artifact regression, when present,
appears before control regressions.

## Optional governance receipt

To focus the suggestion on a scoped read and approval-gated write, supply both
flags. Use the full current lowercase OSS commit ID from an independent source.
Keep the [sanitized governance input](governance.md) local. Never supply raw
transcripts, URLs, credentials or customer data. With neither flag the report
retains its original shape and suggestion priorities.

Run this synthetic example from the repository root in a fresh shell.

```sh
go build -o ./ina-weekly-review ./cmd/ina-weekly-review
cat > current.json <<'JSON'
{
  "service": "demo",
  "week": "2026-11-23",
  "as_of": "2026-12-01T10:03:00Z",
  "artifact_verified": true,
  "controls": [{"id": "hosted", "status": "unknown"}]
}
JSON
sha=0123456789abcdef0123456789abcdef01234567
./ina-weekly-review -governance testdata/governance/demo.json \
  -oss-sha "$sha" < current.json > review.json
./ina-weekly-review -governance testdata/governance/incomplete.json \
  -oss-sha "$sha" < current.json
```

The first report requests a redacted operational sample. The second asks for
fresh test evidence because the write records use different request IDs.
Both retain one unknown control and zero covered controls. Add
`-previous previous.json` to either command for the usual engine comparison.
The receipt never changes that comparison, artifact verification, evidence
requests, drafts or closure checks. It enables no publication or dispatch.

For version 1, read `governance_receipt` on stdout (in `review.json` above).

- `snapshot` is always `current_test`, separate from the reviewed week.
  `hosted_coverage` is always false. `status` is `matched` or `needs_test`.
  The latter includes a fixed `reason` for the first gap. Malformed files,
  invalid policies, files over 1 MiB and unpaired flags fail the command.
- `source_sha` must equal `current_sha`. `source` is `synthetic` or `test`.
  `scope` identifies the test environment. `control_id` identifies this check
  and `control_version` is the declared policy revision. `test_version` names
  the linked-decision test specification and `evaluator_version` the weekly
  evaluation rules. Ina cannot verify the producer build, declared policy,
  environment, current revision or authenticity of the sample.
- `observed_from` and `observed_through` span all four decisions in UTC.
  The read is independent. Hold must precede approval and approval must
  precede release. Every event must fall in the inclusive eight days ending
  at the current `as_of`, even when events follow the reviewed week.
  `expires_at` is the earliest event plus 192 hours. Missing or invalid
  timestamps omit all three fields.
- `evidence_sha256` hashes the exact file bytes, including whitespace.
  Store `key` to suppress repeated suggestions. This SHA-256 includes service,
  control, policy, scope, versions, current revision, evidence digest and
  outcome including reason. Advancing the review date alone keeps the key
  until the outcome changes. A different declared policy changes the key
  and requires matching records. No external policy registry is consulted.

### Hosted sample receipt

Add `-hosted-evidence` to the two governance flags for a version 2 receipt.
Use the [record format](governance.md#prepare-the-evidence-file) and an
independent current source pin. The evaluation clock is the current weekly
snapshot's `as_of`. For the example above, move that time past the last
observation in the synthetic record.

```sh
sed 's/10:03:00Z/10:06:00Z/' current.json | ./ina-weekly-review \
  -governance testdata/governance/demo.json -oss-sha "$sha" \
  -hosted-evidence testdata/governance/hosted.json
```

- The receipt has `snapshot: "hosted_sample"`. Only a complete, current
  sample yields `status: "verified"` and `hosted_coverage: true`. Otherwise
  `status` is `needs_evidence`, `hosted_coverage` is false, `gaps` lists the
  findings and `reason` gives the first one. Invalid file contents also
  produce a gap. Missing flags, unreadable or oversized files fail the
  command. There is no fallback to a local match.
- `input_sha256` hashes the exact four-event file. `evidence_sha256` hashes
  the exact separate record. The key binds both digests, snapshot, versions,
  service, scope, control, pin and outcome. `observed_from` and
  `observed_through` include all supporting observations. `expires_at` is
  eight days after the earliest one.
- `decision_mode` distinguishes scripted and attended decisions.
  `deployment_method`, `deployment_observed_at` and `deployment_timing`
  describe the binding. `execution_kind`, `executed_at` and `final_event`
  distinguish the execution record from the fourth decision timestamp.
- The separate top-level `verified_hosted_samples` count is 1 or 0. This
  example yields 1 for the synthetic rehearsal and leaves the weekly
  control unknown. The suggestion requests another independent sample or
  evidence for the gaps. Weekly counts, coverage, regressions, drafts and
  closure eligibility are unchanged. Population coverage remains unknown.
