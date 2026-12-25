# Compare one decision sample with a policy

Can a scoped agent read assigned data and require approval for changes?
Use this offline report to review two requests from one test scope.
From the repository root, run either synthetic demonstration with Ina installed.

```sh
ina governance -input testdata/governance/demo.json -out governance.html
ina governance -input testdata/governance/incomplete.json -out incomplete.html
```

Open the new HTML files locally. In the [demo](../testdata/governance/demo.json),
the read was allowed and the write was held, approved by a different actor
and then allowed. In the [incomplete sample](../testdata/governance/incomplete.json),
the approval belongs to a different request. Only the read matches.

The local comparison reads one file up to 1 MiB. It creates a new owner-only
HTML file (0600) with no external resources and prints a short summary.
It runs no agents and contacts no service. Exit 0 means the report was
written, including reports with gaps. Invalid input or file errors exit 2.

## Prepare a sample

Copy the demo shape. Supply only synthetic or sanitized test decisions.
Set `sanitized` to `true` and `source` to `synthetic` or `test`. Remove all
personal identifiers, credentials, URLs, prompts, payloads and tool results
before creating the file. Map each identity consistently to a unique alias.
Ina cannot authenticate these mappings or detect a false declaration.

Use the following prefixes with a positive integer of up to six digits,
without leading zeros. Repeat the policy binding in every decision.

| Field | Example | Meaning |
| --- | --- | --- |
| revision | policy-2 | Policy snapshot |
| agent | actor-1 | Scoped actor |
| dataset | data-3 | Assigned dataset |
| scope | test-1 | One test deployment |
| commit | See demo | Full lowercase 40-digit hexadecimal commit ID |

The policy declares `read_tool` and `write_tool` aliases such as `tool-1` and
`tool-2`, with `read` set to `allow` and `write` set to `require_approval`.
Each event supplies its operation, corresponding tool, actor, decision,
request alias and UTC time. Use RFC3339 timestamps ending in `Z` for `at`,
with whole seconds or a decimal point and one to nine fractional digits.
For example, `2026-12-01T10:01:00.123456Z` records microseconds. Preserve
the observed precision. Events may occur within the same second.

| Event | Operation | Actor | Decision | Example request |
| --- | --- | --- | --- | --- |
| read | read | actor-1 | allow | req-1 |
| hold | write | actor-1 | require_approval | req-2 |
| approval | write | actor-2 | approve | req-2 |
| release | write | actor-1 | allow | req-2 |

The three write events must share one request distinct from the read
and have strictly increasing timestamps. The read is independent.
Missing or mismatched events leave the affected evidence incomplete.
Unknown or repeated keys and invalid policy declarations reject the file.

A match describes only the supplied decisions. It cannot show that a tool
executed, that unassigned data was inaccessible, that every change required
approval, or that these controls apply in any other environment.

## Evaluate one hosted sample (version 2)

Keep the four-event input above and add a separate local JSON file. Use
`source: "test"` for a sanitized hosted test and `"synthetic"` for a rehearsal.
Without the extra file the result remains a version 1 test comparison.
Replay the [synthetic record](../testdata/governance/hosted.json) like this.

```sh
sha=0123456789abcdef0123456789abcdef01234567
ina governance -input testdata/governance/demo.json \
  -hosted-evidence testdata/governance/hosted.json -oss-sha "$sha" \
  -as-of 2026-12-01T10:06:00Z -out hosted.html
```

For a new sample, supply the independently pinned current source revision
with `-oss-sha`. Omit `-as-of` to use the current UTC time. Use a fixed UTC
time only for replay. Each file has a 1 MiB limit. Keep both files private.
Ina reads no live deployment, identity service or receiver.

### Prepare the evidence file

1. Sanitize all four decisions first. Retain the precision of every UTC time,
   including trailing zeros. For a completed call without an explicit release,
   use the final allowed outcome and completion time in the fourth (`release`)
   slot. Label the observation `completion` in the evidence. Never infer a
   separate release from a completion.
2. Run `shasum -a 256 decisions.json` on the **final bytes** of the input.
   Copy only the 64 lowercase hex digits into `input_sha256`. Even a changed
   trailing newline requires a new digest.
3. Copy the example record and replace the fields below. All are required,
   including false flags and zero counts. Use local aliases only. Each alias
   prefix takes the same positive 1–6 digit suffix as in the decision file.
   Use one consistent mapping across both files. Never copy credential
   material, raw IDs, names, URLs, payloads, logs or free-form messages.

In the table, dots indicate nested JSON objects. Commits are 40 lowercase
hex digits. Image and revision digests use `sha256:` followed by 64 lowercase
hex digits. Use the actual observed selection revision digest each time.
All timestamps follow the UTC format above.

| Field or group | Required values and joins |
| --- | --- |
| `version`, `input_sha256` | Integer `2` and the bare decision file digest. |
| `deployment.image_digest`, `source_sha`, `deployment_commit` | Deployed image digest, source commit matching the policy and pin, and commit of the deployment definition. |
| `deployment.method`, `observed_at`, `timing` | `runtime_metadata`, `deployment_record` or `image_inspection`, observation time, and `during` or `after`. |
| `credential.id`, `agent`, `assignment` | `cred-1`, policy agent and assignment alias such as `assignment-1`. |
| `assignment.id`, `dataset`, `tool_set` | Same assignment alias, policy dataset and tool set alias such as `set-1`. |
| `tool_set.id`, `read_tool`, `write_tool`, `revision_digest` | Same set alias, two distinct tools from the policy and the set revision digest. |
| `selection.before`, `selection.between`, `selection.after` | Each has `assignment`, `tool_set`, `revision_digest` and `at`. The first three must match the assignment, set and revision above in all three snapshots. |
| `read`, `hold`, `refused`, `declined` | Each has `credential` (same credential alias), `request` (four distinct `req-` aliases) and `audit` (four distinct `audit-` aliases). Match read and hold requests to the decisions. |
| `hold.marker` | Approved write marker such as `marker-1`. |
| `votes` | Array of exactly one object. Give it a distinct `audit`, held `request`, `reviewer` matching the approving actor and different from the agent, `decision` of `approve`, exact approval `at` and boolean `scripted` (false means attended). |
| `execution.kind`, `audit` | `event` needs a new, distinct audit alias. `original_call` reuses the hold audit alias for execution recorded on that call. |
| `execution.approved_request`, `marker`, `at`, `final_event` | Held request and marker, execution time strictly after the vote, and meaning of the fourth decision time. Use `release` for an explicit release at or before execution or `completion` for completion at or after execution. |
| `receiver.approved_marker`, `approved_count`, `before_vote_count` | Held marker, total integer count 1 and count of that marker before approval 0. |
| `receiver.declined_marker`, `declined_count`, `observed_at` | Declined marker, integer count 0, and observation time at or after both execution and terminal decline. |
| `refused.tool`, `reason`, `at` | A `tool-` alias outside the selected pair, exact reason `tool_not_in_set`, and refusal time. A generic denial is insufficient. |
| `declined.tool`, `marker`, `held_at`, `at`, `terminal`, `executed` | Policy write tool, distinct `marker-` alias, hold time, later terminal time, `declined` and boolean `false`. |

### Interpret the result

The call interval spans the four decisions, execution, refusal, decline hold
and terminal decline. Take the selection snapshots before the first event,
strictly inside the interval and after the last event. Deployment timing is
`during` from the first through the last call event inclusive, or `after` if
observed later. A later binding is allowed and shown explicitly. It cannot
establish which image ran at the time of the calls.

All observations, including the selections, receiver and deployment record,
must fall in the inclusive 192 hours ending at evaluation. The oldest
observation determines expiry. A fresh deployment lookup cannot extend it.
The report names gaps and withholds the entire hosted result on any gap.
A scripted decision stays labeled scripted. Even a complete result only
checks consistency of **one supplied sample**. It cannot establish the
authenticity of the records or enforcement across a population.

The [fixture cases](../testdata/governance/hosted-cases.json) apply to the
example above. Each `replace` entry replaces a whole top-level field of
`hosted.json`. Use the example pin and replay time unless a case supplies
`pin` or `as_of`. The `gap` text identifies an expected failure. See the
[weekly review](weekly-review.md#hosted-sample-receipt) for receipt fields.
