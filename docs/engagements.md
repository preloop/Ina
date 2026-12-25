# Working with outside reviewers

A first party cannot attest to itself. This page covers two kinds of outside
work: an [independent security assessment](#independent-security-assessment)
and a [CPA readiness handoff](#cpa-readiness-handoff). They have different
reviewers, terms, documents and budgets. One cannot stand in for the other.

`ina engagement` keeps records and writes documents on your machine. It runs
no test, contacts nobody and sends nothing. No provider is endorsed, engaged
or presented as a partner. Results of Ina's own checks never enter these
records. Keep them in separate files with a first-party label.

## Independent security assessment

### See the synthetic example

```sh
work=$(mktemp -d)
ina engagement demo -dir "$work/demo"
ina engagement history -dir "$work/demo"
ina engagement status -dir "$work/demo" -as-of 2026-07-24T09:00:00Z
```

The example covers scope, approvals, two signed deliveries (JSON and SARIF),
a disputed finding, a withdrawn one, a retest that failed and a retest that
closed a finding. Its keys are derived from public text and prove nothing.

- [Provider brief](../internal/extfindings/testdata/provider-brief.md):
  private scope, contacts and handling terms.
- [Redacted disclosure](../internal/extfindings/testdata/disclosure.md): one
  row per finding with severity, status and retest dates.
- [Buyer summary](../internal/extfindings/testdata/buyer-summary.md): scope,
  dates, provider, totals, retest state and limits.

### Record the engagement

Print a synthetic record, replace every value, then create the workspace.

```sh
ina engagement starter > record.json
openssl genpkey -algorithm Ed25519 -out owner.pem && chmod 600 owner.pem
openssl pkey -in owner.pem -pubout | sed -n 2p   # value for owner.public_key
ina engagement init -record record.json -dir "$work/engagement"
```

The provider creates its own key and gives you only the public line. Confirm
its fingerprint over a second channel. `ina engagement status` prints both.

| Field | Requirement |
| --- | --- |
| `id`, `service` | An id such as `ENG-2026-001` and the service name |
| `owner` | The rights holder, the signing role and its public key |
| `owner.verification` | Method (`registry_and_callback`, `signed_contract` or `in_person`), identity and rights references, and a verifier other than the signatory. Control of a DNS name is not accepted |
| `provider` | Organization, reviewer role, public key and a dated qualification check |
| `provider.independence` | Conflict statement and an explicit `common_ownership: false` |
| `provider.naming_permission` | Reference to written permission. If empty, shared documents withhold the name |
| `scope[]` | One named target per entry (`T-1`), its environment and host. A target on third-party hosting needs a permission reference. Wildcards are refused |
| `exclusions[]`, `restrictions[]` | At least one exclusion, and any forbidden techniques |
| `window`, `retest_window` | Inclusive UTC days, at most 90 days each. The retest window is optional |
| `emergency_contacts[]` | At least one for the `owner` and one for the `provider` |
| `legal_review`, `oversight` | Role, date and reference for each |
| `handling` | Confidentiality reference and a disposal date after the last window |
| `buyer_wording` | The only scope text that can enter a shared document |

Ina checks that the record is complete and consistent. It cannot check that a
reference is genuine or that a provider is qualified.

### Approvals

Contact and testing need separate approvals signed by the owner. Consent is
refused until a contact approval is on record. Approving one never implies
the other.

```sh
ina engagement prepare contact -dir "$work/engagement" -expires 2026-08-15 \
  -reason "Ask for a proposal" -out contact.json
ina engagement sign -in contact.json -key owner.pem -out contact.signed
ina engagement sign -in contact.json -key owner.pem -out contact.signed -confirm
ina engagement apply -dir "$work/engagement" -in contact.signed
```

The first `sign` shows the statement and writes nothing. `-confirm` signs it
locally. Repeat with `prepare consent` before testing. The consent contains
the whole record, so the signer reads the exact scope. Statements use the
same envelope as [Ina receipts](free-cli.md#verify-a-hosted-report): pure Ed25519
over the payload bytes, with a type inside the payload that prevents reuse
for another purpose.

An approval is refused when it is:

- **expired**, or has no expiry, or outlasts the last authorized day. A
  contact approval lasts at most 90 days
- **incomplete**, unsigned, or presented before the contact approval
- **mismatched**, meaning another engagement, provider, signatory, key, scope,
  exclusion or date, or signed before the current terms were recorded
- **revoked**, meaning signed before the latest revocation

To stop, use `prepare revocation`, sign it and apply it. It ends the contact
approval and the consent. Phone the emergency contact first, since recording
a revocation notifies nobody. `ina engagement amend` records new terms and
also ends any consent. It needs no signature because it can only remove
authority. A change of party or key needs a new engagement.

`status` exits 0 only when a consent covers the current day and 3 when it does
not. It reports the record and is not itself permission to test.

### History

`authorization.jsonl` and `findings.jsonl` are append-only. Each line holds
the digest of the one before it, and every command verifies the chain and all
signatures again. Refused input is not written. Store the head digest printed
by `ina engagement history` somewhere else: a local file cannot show that its
newest lines were removed, and the machine's clock supplies the times.

The workspace must be a new directory outside Git checkouts. It is readable
only by you (0700, files 0600). Ina refuses links and shared permissions.

### Receive findings

The provider describes a delivery, signs it and sends it with the report over
the agreed private channel. These two commands need no access to your workspace.

```sh
ina engagement findings delivery -meta delivery-meta.json -report report.json -out delivery.json
ina engagement sign -in delivery.json -key reviewer.pem -out delivery.signed -confirm
```

```json
{
  "id": "D-1",
  "engagement": "ENG-2026-001",
  "provider": "Example Testing Cooperative (fictional)",
  "reviewer": "Lead reviewer",
  "format": "ina-findings-v1",
  "methodology": {"standard": "OWASP WSTG 4.2", "summary": "Private description"},
  "tested_from": "2026-06-15",
  "tested_to": "2026-06-24",
  "covered": ["T-1", "T-2"],
  "limitations": ["The database configuration review was not performed"]
}
```

`methodology.standard` is a public method name and appears in shared
documents. The summary and limitations stay private. At least one limitation
is required.

Import checks the reviewer's signature, the report digest, the parties, the
covered targets and the testing dates. Every date must fall within one
recorded consent and window. The day a consent was recorded counts. The day it
ended early does not. Targets are compared with the scope the owner signed for
those dates, so a later amendment cannot authorize past testing. If a date or
target falls outside, stop and use the emergency contacts.

```sh
ina engagement findings import -dir "$work/engagement" -in delivery.signed -report report.json
ina engagement findings list -dir "$work/engagement"
```

**JSON (`ina-findings-v1`).** See the
[sample report](../internal/extfindings/testdata/report.json). The top level
has `version` (1), `engagement`, `provider` and `findings`. An empty list
reports none. Unknown and repeated fields are refused.

| Finding field | Requirement |
| --- | --- |
| `id` | Unique, such as `F-1` |
| `title`, `description` | Required text, at most 400 and 4000 bytes |
| `severity` | `critical`, `high`, `medium`, `low`, `informational` or `unrated` |
| `target` | A scope id the delivery covers |
| `evidence[]` | At least one `label` and `sha256`. The provider keeps the file |
| `location`, `recommendation` | Optional |

**SARIF 2.1.0 (`sarif-2.1.0`).** See the
[sample log](../internal/extfindings/testdata/report.sarif). Results become
findings named after the delivery, such as `D-2-001`. Severity comes from the
rule's `security-severity` score (9.0 critical, 7.0 high, 4.0 medium, above 0
low). Otherwise the level is mapped: `error` high, `warning` medium, `note`
low. The list says which was used. The import notes report unsuccessful runs,
undecided results, suppressed results (imported anyway), results that describe
no present problem, and withheld text. A run without a result list, results in
external files and a tool named Ina are refused. If a delivery covers several
targets, SARIF findings are listed as `unassigned`, and their retest needs consent for
all of those targets.

A report is limited to 4 MiB and 1000 findings. Text resembling a credential
is refused in JSON and withheld from display in SARIF. The original report is
kept in the private history either way, so ask the provider to rotate and
remove anything real.

### Remediation, disputes and retests

```sh
ina engagement findings assign -dir "$work/engagement" -finding F-1 -owner "API lead" -due 2026-07-17
ina engagement findings dispute -dir "$work/engagement" -finding F-3 -reason "Accepted link lifetime"
ina engagement findings retest -dir "$work/engagement" -finding F-1 -date 2026-07-21
ina engagement findings decision -dir "$work/engagement" -finding F-1 -outcome closed \
  -retested 2026-07-21 -evidence "RT-1 transcript=SHA256" -reason "Read is now refused" -out decision.json
```

The reviewer reads and signs `decision.json` with `ina engagement sign`. You
record it with `ina engagement findings apply`. The owner's key cannot sign it.

| Outcome | Effect |
| --- | --- |
| `closed` | Closes the finding. Needs a retest date within consent and evidence |
| `still_open` | Records a failed retest and reopens a closed finding |
| `dispute_upheld` | Rejects the owner's dispute. The finding stands |
| `withdrawn` | The reviewer retracts the finding. Counted apart from closed |

A dispute, an assignment or a claimed fix never closes a finding. A decision
names the finding's digest and must be newer than the last one, so an old
closure cannot be replayed. A missed retest is shown as overdue. A scheduled
retest whose consent has ended is shown without authorization.

### Share a result

```sh
ina engagement brief -dir "$work/engagement" -out provider-brief.md
ina engagement findings disclosure -dir "$work/engagement" -out disclosure.md
ina engagement findings buyer -dir "$work/engagement" -out buyer-summary.md
```

The brief needs a contact approval in force. The other two need at least one
signed delivery. Both are drafts written by the owner that restate independent
results, and they say so. They omit finding text, targets, locations, evidence,
owners and dispute reasons. Targets without a result are reported as unknown.
Report digests let a reader confirm the deliveries with the provider.

### Assessment provider eligibility and independence

Record the date, source and reviewer of each check. Leave a gap pending.

1. Verify the legal entity, relevant experience with this kind of target,
   named testers, insurance and how the provider vets its staff.
2. Obtain a written independence statement. A provider under common ownership
   is refused. Review financial interests, referral fees and whether the
   provider designed, built or operates what it will test.
3. Keep the outcome out of the commercial terms. Payment cannot depend on the
   number or severity of findings or on a closure.
4. Agree who decides disputes. The reviewer rules on findings. The owner
   decides remediation and may publish an objection, not edit a result.
5. Repeat the check when staff, ownership or scope changes.

### Assessment confidentiality

Sign confidentiality terms before sharing the brief. They should cover
permitted use, named people, subcontractors, storage region, encryption,
incident notice, onward disclosure and what the provider may say publicly.
Use synthetic accounts and data in scope. Exchange evidence by label and
digest, and keep raw captures with the provider. Get separate written approval
of the exact file, recipient and expiry before sharing a disclosure or a buyer
summary. A small count can reveal a restricted detail, so check it first.

### Assessment scope template

`ina engagement starter` is the machine-readable form. Agree on these points.

| Decision | Record |
| --- | --- |
| Rights | Who owns each target, and third-party permission for hosted ones |
| Boundary | Named targets, environment, accounts and explicit exclusions |
| Method | Public standard, forbidden techniques and rate limits |
| Time | Test window, retest window and time zone of the contacts |
| Safety | Emergency contacts, stop conditions and incident handling |
| Review | Legal reviewer and an overseer outside the delivery team |
| Output | Report format, severity scale, evidence labels and signing key |
| End | Disposal date, holds and proof of deletion |

### Assessment deliverables

| Document | From | Audience |
| --- | --- | --- |
| Signed delivery and report | Provider | Owner only |
| Signed retest decisions | Provider's reviewer | Owner only |
| Provider brief | Owner | Named provider staff, after contact approval |
| Redacted disclosure | Owner, restating the provider | Approved recipient under confidentiality terms |
| Buyer summary | Owner, restating the provider | Approved buyers |

An opinion signed by the provider for publication is a separate document that
the provider writes under its own name.

### Assessment retention

Agree on a deadline for every copy before testing and record it in
`handling.delete_by`. As an illustration, end the provider's access when the
retest window closes and dispose of working copies within 60 days. Ina deletes
nothing. The histories are append-only, so disposal means removing the whole
workspace and its backups. Before that, keep only what a contract, law or a
dated hold requires, with an owner and a review date. Keep the signed
approvals at least as long as anyone may ask whether the testing was allowed.
Record who deleted what and when.

### Illustrative assessment budget

These assumptions are separate from the CPA budget below. They are planning
examples and not a quote or an offer.

| Item | Assumption | Amount |
| --- | --- | ---: |
| Owner: scope, checks, approvals | 10 hours at €100 | €1,000 |
| Owner: triage and disclosure review | 8 hours at €100 | €800 |
| Provider: two targets | 8 days at €1,200 | €9,600 |
| Provider: one retest | 1.5 days at €1,200 | €1,800 |
| Total | | €13,200 |

Remediation, legal fees, further retests and taxes are excluded. Ask providers
for their own prices. Estimate again when targets or dates change.

## CPA readiness handoff

The service operator prepares two first-party documents. A buyer can see which
period the worksheet covers and where evidence is missing. A prospective CPA
reviewer needs a private cover note with the scope, open requests and responsible
roles. Neither document contains an independent opinion. Only the outside firm
can speak for its own work.

### Generate the two examples

Use the installed CLI or substitute `go run ./cmd/ina` for `ina` in a checkout.
These commands use only the [synthetic worksheet](../internal/readiness/demo.json)
behind `ina readiness demo`. They accept no worksheet or provider input.

```sh
work=$(mktemp -d)
ina engagement cpa-demo buyer -out "$work/buyer.md"
ina engagement cpa-demo handoff -out "$work/cpa-handoff.md"
```

Each command creates one owner-only Markdown file (0600). Existing files and
symlinks at the destination are refused. Choose a private local directory you
control. Nothing goes to a network, model or sharing service. The examples
grant no permission to contact a firm or disclose a document.

- [Buyer summary](../internal/engagement/testdata/buyer.md) shows five listed
  controls and four open tasks. Two tasks are late and one has no deadline.
  The draft uses dates, counts and fixed scope language. It omits free text
  from the worksheet, including systems, vendors, owners and evidence references.
- [Private CPA handoff](../internal/engagement/testdata/cpa-handoff.md) pairs
  each open request with its owner, deadline and timing as of 2026-07-15.
  One request has no owner. The note asks which approvals cover the period
  and which records would address the gaps. Keep it out of the buyer copy.

Both samples leave confidentiality coverage unknown because the worksheet
declares that category but lists no control for it. A completed task alone
cannot establish that a control operated. Keep first-party material separate
from any independent report, including in file names and distribution lists.

### CPA eligibility and independence

Before selecting a firm, the engagement owner should record the date, source
and reviewer for each check. Leave eligibility pending if evidence is missing.

1. Verify the legal entity and the responsible CPA's current standing with
   the applicable licensing authority. Confirm relevant SOC 2 experience,
   capacity for the proposed period and peer review status where applicable.
2. Obtain the firm's written assessment of independence and any conflicts.
   Review common ownership, financial interests, referral fees, prior advisory
   work and any role in designing or operating the controls. Reassess after
   changes in staffing, scope or commercial terms.
3. Keep control decisions, remediation and the accuracy of representations
   with management. The firm decides what evidence is sufficient and whether
   it can accept any later examination. Use a different eligible firm if a
   conflict cannot be resolved. Payment cannot depend on the outcome.
4. Confirm confidentiality terms, data location, access restrictions,
   subprocessors, incident notification and deletion procedures. Require the
   same terms for anyone the firm authorizes to handle the material.

### CPA scope template for management

Complete this privately before preparing real material. The CLI examples
cannot approve an engagement or verify any entry.

| Decision | Record |
| --- | --- |
| Parties | Legal issuer, service owner, proposed recipient and reviewer roles |
| Purpose | Readiness questions, requested deliverables and intended readers |
| Time | Point in time or review period, cutoff date and delivery window |
| Boundary | Included services, systems, dependencies and explicit exclusions |
| Criteria | Categories, control owners, missing evidence and known exceptions |
| Handling | Permitted use, storage region, access list and transfer channel |
| Permissions | Approval references for contact, private release and buyer copy |
| End of access | Expiry, deletion owner, hold process and proof of disposal |

For the example, use the tracking API, console and database for January through
June 2026. Exclude the marketing site and office IT. Request a list of missing
records and clarification of the approval dates. The example excludes an
examination, an opinion and any distribution to third parties.

### CPA deliverables and release decisions

**Buyer draft.** Identify the issuer, service boundary, exclusions, dates,
unknowns and limitations. Use aggregate counts. Suppress even an aggregate
if it could identify a person or reveal restricted information. Preview the
exact copy with the owner and obtain written approval for its audience and
validity period. Withdraw stale copies and record any replacement.

**Private cover note.** List the questions for the firm, unresolved requests,
owners, dates and missing information. Identify the version of the supporting
material separately. Ask the firm to confirm receipt and return any additional
requests through the agreed private channel. Record outstanding items even
when the firm has received every file.

**Supporting material.** Use [`ina readiness`](readiness.md) for the auditor
evidence package. To review the example worksheet locally, run
`ina readiness demo`. For a private worksheet, start with
`ina readiness report -input worksheet.json -out worksheet.md`.
Reconcile the package with the approved request list. Include the service
description, period and criteria, control mapping, design approvals, dated
operating evidence, evidence index, exceptions and open items as authorized.
Identify missing and out-of-period records. The cover note neither builds
nor attaches this package.

**Authorization.** Obtain separate written approval before contacting a firm.
Before sharing, verify the recipient independently and require confidentiality
terms covering permitted use and onward disclosure. Remove unnecessary personal
data, secrets and raw logs. Have the rights holder and privacy reviewer inspect
the exact files, including attachments and metadata. Record approval of that
version, recipient, purpose, channel and expiry. Changes require fresh approval.
Send only via an approved encrypted channel with individual access. Never share
the whole working directory. Revoke access on withdrawal or misdelivery and
notify the designated incident contact.

### CPA retention and disposition

Agree on a deadline for each copy before transfer. For example, end access
after 14 days and delete working copies within 30 days of closing the request.
These are illustrative intervals. Document contractual, legal and professional
obligations separately, including the firm's own workpaper retention. Limit
any hold to the required records, assign a review date and restrict access.
Track recipient copies and backup expiry. Record return or deletion with the
responsible role and date. A revoked link cannot recall a downloaded copy.
The CLI never expires files automatically.

### Illustrative preparation budget

For one service, one period and one clarification round, assume two hours to
agree scope, four to reconcile the evidence index and two to review redactions
and approvals. At an illustrative internal cost of €100 per hour, allow €800
for CPA readiness preparation. Re-estimate if systems, periods or requests
change. The budget excludes the firm's fees, any examination, remediation and
other services. It is a planning example only. No firm is endorsed or engaged.
