# SOC 2 readiness from one local worksheet

`ina readiness` turns a local JSON worksheet into a scope workbook, evidence
report, action plan and private review package. It runs offline without a model,
repository access or uploads. Reports use the worksheet date and are repeatable.
Only export and verification use the system clock.

The report restates what you declared and lists the gaps visible in it. It verifies nothing, gives no rating and makes no statement about meeting any standard. An empty gap list means the input shows no gap of that kind, not that a control works.

## Walk through the synthetic example

From the repository root on macOS or Linux, run these commands together.
The example sets expiry to midnight UTC seven calendar days ahead.

```sh
umask 077
work=$(mktemp -d)
GOPROXY=off go build -o "$work/ina" ./cmd/ina
expiry=$(date -u -v+7d +%F 2>/dev/null || date -u -d '+7 days' +%F)
"$work/ina" readiness demo -input > "$work/demo.json"
"$work/ina" readiness workbook -input "$work/demo.json" -out "$work/workbook.md"
"$work/ina" readiness report -input "$work/demo.json" -out "$work/report.md"
"$work/ina" readiness next -input "$work/demo.json"
"$work/ina" readiness export -input "$work/demo.json" -out "$work/review.zip" -recipient reviewer-001 -expires "$expiry"
"$work/ina" readiness verify -input "$work/review.zip" -recipient reviewer-001
```

Open `workbook.md` and `report.md` in `$work`. Notice the unlinked disposal
control, the missing February joiner review, a March with no activity and
an April with unknown coverage. The [expected report](../testdata/readiness/demo-report.md)
shows the private lookup. Check the five Markdown documents in `review.zip`
against those reports. The separate `review.zip.access.jsonl` should record
export and verification.

## Start with your own service

In a private directory, use `umask 077` and `ina readiness starter > readiness.json`.
Keep one dated copy per revision. Replace the placeholders, edit the scope
and run `ina readiness workbook -input readiness.json`. Set the objective,
enter evidence references and run `ina readiness next -input readiness.json`.
Use the plan to assign the missing work. The proposed service owner is a
fallback role. Confirm assignments with the team. Open tasks without dates
come first. An expired exception needs resolution even if it had approval.

For **Type I**, prepare the system description and show how controls were
designed and put in place at a particular date. For **Type II**, also retain
evidence of operation over the examination period. Agree the dates, scope,
management assertion, sample selection and work required with an independent
CPA. Ina gives no assurance or prediction of timing or outcome.

Use `ina readiness --help` for the command list. The standalone
`./cmd/ina-readiness` entry point accepts the same subcommands. Markdown
reports print to standard output unless you supply `-out`, which creates a
new private file. Existing files are never replaced. Success means the
requested action completed. Gaps do not change the exit status. Invalid input
and failed verification return nonzero.

## Input (version 1)

One JSON object of at most 1 MiB. Unknown fields are rejected. Dates are `YYYY-MM-DD`.

| Field | Required | Meaning |
| --- | --- | --- |
| `version` | yes | `1` |
| `organization` | no | Name shown in the scope |
| `service.name` | yes | The service being assessed |
| `service.boundary` | no | What is inside and outside the assessment. Reported as a gap when empty |
| `objective.type` | yes | `point_in_time` or `review_period` |
| `objective.as_of` | yes | The date the worksheet describes. Used in place of today's date |
| `objective.period_start`, `objective.period_end` | review period only | First and last day of the period. The end must be after the start. Not allowed for `point_in_time` |
| `optional_categories` | no | Any of `availability`, `confidentiality`, `processing_integrity`, `privacy`. Security is the baseline and always in scope |
| `systems[]` | no | `name` (required), `description`, `owner` |
| `vendors[]` | no | `name` (required), `service`, `owner`, `reviewed` (date of the latest review) |
| `controls[]` | no | See below |
| `tasks[]` | no | `title` (required), `owner`, `due`, `done` |
| `scope`, `applicability[]` | no | [System description and catalog decisions](#scope-workbook) |
| `reviews[]` | no | [Cadence, sources and samples](#recurring-evidence) |
| `changes[]`, `exceptions[]` | no | [History and time-limited decisions](#private-reviewer-package) |

Each control uses the fields below.

| Field | Required | Meaning |
| --- | --- | --- |
| `id` | yes | Unique label such as `AR-1` |
| `area` | yes | `access_reviews`, `changes`, `incidents`, `backups`, `vendor_reviews` or `other` |
| `category` | no | `security` (default) or a listed optional category |
| `description` | yes | What the control does |
| `owner` | no | Role responsible for it |
| `design.document`, `design.approved` | no | Where the control is written down and the date that document was approved |
| `evidence[]` | no | `date` and `description` (both required) and a short `reference` such as a ticket label |

## Design versus operating evidence

A **documented design** says what should happen: a policy or procedure and its approval date. **Dated operating evidence** shows that it did happen on a given day: a signed-off review, a restore rehearsal record, an incident review. The report keeps the two apart for every control.

- **Point in time** (`point_in_time`): each control needs a documented, approved design on or before `as_of`. Operating evidence is listed for context and is not expected.
- **Review period** (`review_period`): each control also needs at least one evidence record dated inside the period. A design approved after the period started is listed because it does not cover the whole period.

## What the report lists

| Section | Listed when |
| --- | --- |
| Missing owners | A system, vendor, control or open task has no `owner` |
| Design and operating evidence | No design document, no approval date, or (review period) no evidence dated inside the period |
| Out-of-period evidence | Evidence, a vendor review or a design approval is dated after `as_of`, or (review period) outside the period |
| Overdue tasks | An open task is due before `as_of` |
| Other gaps | Empty boundary, no systems, one of the five areas without a control, an optional category without a control, a vendor without a dated review, an open task without a due date |

For a point-in-time objective any vendor review dated on or before `as_of` is accepted, however old. Judge its age yourself.

## Privacy

The report describes internal systems, owners and vendors. Keep it private and review it before sharing.

- Use roles such as `Security lead` for owners, and short labels such as `REVIEW-131` for references. Do not paste evidence content, personal data or secrets into the worksheet.
- Text that looks like a credential, a link or an email address is rejected, as are control characters, leading or trailing spaces and values over 400 bytes. This screen is a backstop and does not replace your review.
- Error messages name the field at fault, for example `systems[0].owner`, and never repeat input values or file paths.
- Input text is escaped so it cannot add Markdown or HTML to the report.

## Scope workbook

Run `ina readiness workbook -input readiness.json -out workbook.md`. Start with the
service commitments a buyer relies on. Edit the JSON and regenerate the workbook.
Empty sections and undecided controls stay visible. All additions to version 1
are optional.

- In `scope`, describe `commitments`, `data_flow`, `people`, `procedures` and
  `assumptions`. Pair these with the existing service boundary and systems.
  Set each system's `kind` to `api`, `application`, `database`, `storage`,
  `network`, `identity`, `monitoring` or `other`.
- For `scope.responsibilities[]`, give a `party` (team, customer or provider),
  `activity` (access, changes, training, incidents, recovery, data, infrastructure
  or oversight) and `detail`. Say who does the work and who checks it.
- For each vendor describe the provider's work, dependencies and retained duties in
  `boundary`. Select a `method` of `inclusive` (include provider controls),
  `carve_out` (exclude those controls and describe oversight) or
  `not_subservice`. Agree treatment with the practitioner.
- Review Security and choose optional categories based on promises about uptime,
  restricted data, processing outputs and personal information. Only selected
  categories contribute optional identifiers. A selected category still needs
  worksheet controls and review beyond this partial catalog.
- In `applicability[]`, record each `catalog_id` once with `decision` of `include`
  or `exclude` and a `reason`. For included rows, set `control_id` to the related
  local control. An absent link stays open. Excluding a catalog activity does
  not remove a criterion or resolve a gap.

### Identifier review

The crosswalk uses activity-specific suggestions, narrower than the domain
references in the [catalog](catalog.md). The rationales are Ina's own.
Checked the identifiers against [AICPA TSP section 100, archived public
edition](https://web.archive.org/web/20220901034236id_/https://us.aicpa.org/content/dam/aicpa/interestareas/frc/assuranceadvisoryservices/downloadabledocuments/trust-services-criteria.pdf) on 2026-12-25.
The [AICPA publication page](https://www.aicpa-cima.com/resources/download/2017-trust-services-criteria-with-revised-points-of-focus-2022)
lists the 2022 revision to points of focus. Its download requires sign-in.
We checked the identifier structure only. No AICPA endorsement is implied.

- Common identifiers include CC3.2, CC5.1, CC6.1, CC6.2, CC6.3, CC6.5,
  CC6.7, CC7.1, CC7.2, CC7.3, CC7.4, CC7.5, CC8.1, CC9.1 and CC9.2.
- Optional identifiers include A1.1, A1.2, A1.3, C1.1, C1.2, PI1.1, PI1.3,
  PI1.4, P4.3, P6.1 and P6.4.
- Unconfirmed identifiers — none in this crosswalk.

## Recurring evidence

For a review period, `report` checks each calendar interval separately.
A single dated record in the control section cannot fill a missing month.
The team reconciles the source against an independent inventory or counts
and retains both privately. Ina never opens a reference or checks the source.

Use one entry in `reviews` per activity. The keys are `joiners`, `leavers`,
`changes`, `training`, `incidents`, `restores` and `suppliers`. Supply a role
in `owner` and a `cadence` of `monthly`, `quarterly` or `annually`. Pick a
cadence for checking the population, even for controls that operate per event.
A missing schedule is unknown. Point-in-time reports skip these checks.

```json
{
  "activity": "changes", "owner": "Release lead", "cadence": "monthly",
  "windows": [{
    "start": "2026-01-01", "end": "2026-01-31",
    "source": "MERGES-JAN", "population": 18, "reconciled": true,
    "target": 2, "samples": ["CHANGE-1", "CHANGE-2"], "reviewed": "2026-01-31"
  }]
}
```

- Each `windows` entry covers one inclusive calendar interval, clipped at both
  ends to the objective. Lists and scheduled intervals are limited to 200 each.
  Use an opaque `source` label. Record the full count in `population` and set
  `reconciled` only after checking completeness. Missing counts remain unknown.
- Only a fully covered, reconciled, dated zero with a source and no conflicting
  samples or target shows **no activity**. Keep the empty source report.
- Set a positive agreed sample `target` or omit it to expect the entire population.
  List sample references once per activity. A smaller agreed target makes sampling
  visible. It says nothing about statistical sufficiency. Duplicates, partial or
  impossible samples and overlapping windows leave gaps.
- `reviewed` dates the review evidence. A review is due at window end.
  Later evidence stays late, earlier evidence leaves a gap, future dates cannot
  count and future windows are not overdue. Suggested tasks retain the original
  due date. Other follow-ups use `as_of` and propose a service owner when unassigned.
- Set `design.human_confirmed` only after a person confirms the document.
  Set evidence `kind` to `record` (the legacy default), `policy` or `interview`.
  The latter two require an explicit `human_confirmed: true` on that item.
  Missing or false flags create follow-ups. Approval dates never imply confirmation.
  Policies always remain context. Only confirmed interviews can count as dated
  operating records. Ina relies on your classification and never interprets prose.

## Private reviewer package

```sh
ina readiness export -input readiness.json -out review.zip -recipient reviewer-001 -expires 2027-01-31
ina readiness verify -input review.zip -recipient reviewer-001
```

Choose a future expiry. Use a separate alias of `reviewer-` followed by three
to six digits for each recipient. Review the ZIP before sending it through
your chosen private channel. Nothing is sent by Ina.

The ZIP contains a scoped workbook and crosswalk, change history, exceptions,
population windows with sample references and an evidence index. Every file
is first-party readiness material. Systems and providers follow input order.
Use the private lookup at the end of the **local report** from the same
input revision to answer requests for a role, control or record. Keep the
worksheet, report, local lookup and access history private.

- Add `changes[]` with `date`, `kind` (release, system, scope, procedure,
  provider or control), `reference`, `detail` and an optional worksheet
  `control_id`. Record the history yourself. Ina does not read Git.
- Add `exceptions[]` with `control_id`, `reference`, `reason`, `approver`,
  `granted` and `expires`. The last date is exclusive, 1–90 days after grant,
  following the [control engine limit](control-v2.md). Expired decisions need
  follow-up. No decision suppresses a gap.
- The package keeps dates, counts, flags, selected categories, catalog
  identifiers and fixed choices. It replaces free text and names with aliases
  or presence indicators. No raw files or links are included. For a useful
  redacted description, fill in component kinds and responsibilities, plus
  `scope.delivery` (saas, managed_service, self_hosted, other),
  `scope.data_classes` (account, transaction, personal, payment, health,
  telemetry, other) and `scope.excluded` (marketing, office_it, development,
  support, customer_devices, payments, other). Supply reviewed narrative
  separately if required. Even dates and counts can identify an organization.

### What offline verification covers

Ina creates a new owner-readable ZIP (0400) with read-only entries.
`manifest.json` contains the recipient alias, creation time, exclusive
expiry at **00:00 UTC**, purpose, access mode and SHA-256 for each document.
`manifest.sha256` checks the manifest. Verification rebuilds the exact
archive bytes, refuses a different alias, future creation or expired package,
and never extracts anything. Repacking or adding files breaks the check.
The local clock governs these checks, independently of `objective.as_of`.

Export and verification append UTC events to `review.zip.access.jsonl`
(0600) next to the file, with archive digest, alias and result. Keep the ZIP
in a writable private directory. Verification requires a writable history.
A new copy starts a new history. Unreadable, oversized (over 16 MiB) or
invalid argument requests can fail before logging.

The ZIP is unencrypted. Its holder can open it outside Ina, edit it and
recompute checksums. These checks cannot authenticate the issuer, establish
identity, prevent copying, recall bytes or record outside reads. Enforcing
individual least-privilege grants, read-only sessions, expiry and revocation
at access time and maintaining central access history requires a hosted
service with authenticated recipients. This command makes no hosted grant.
