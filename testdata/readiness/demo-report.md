# SOC 2 readiness worksheet: Example Parcel Tracker

Private first-party working document. It restates what the input file declares and lists the gaps visible in it. Nothing here was verified, and it is not an audit, an attestation or a conclusion about meeting any standard. Review it before sharing; it describes internal systems, owners and vendors.

## Scope

- Organization: Example Parcel Co
- Service: Example Parcel Tracker
- Boundary: Hosted tracking API, web console and the production database. Excludes the marketing site and office IT
- Objective: review period 2026-01-01 to 2026-06-30, described as of 2026-07-15. Controls need a documented design and dated operating evidence inside the period.
- Categories: Security (baseline), Availability (optional), Confidentiality (optional)

## Systems

- Tracking API: Public API and background workers. Owner: Platform lead
- Web console: Customer-facing console. Owner: Product engineering lead
- Production database: Managed relational database. Owner: not recorded

## Vendors

- Example Cloud: Hosting and managed database. Owner: Platform lead. Review: 2026-03-12
- Example Mailer: Transactional email. Owner: Product engineering lead. Review: 2025-09-02, outside the review period
- Example Pager: On-call alerting. Owner: not recorded. Review: no dated review

## Controls

### Access reviews

- AR-1: Quarterly review of production access (Security)
  - Owner: Security lead
  - Design: documented in Access control policy v3, approved 2025-11-20
  - Policy or procedure — human confirmation recorded
  - Operating evidence: 2 dated records inside the review period, 1 outside
    - 2025-12-18 Q4 access review sign-off (REVIEW-104): outside the review period
    - 2026-03-30 Q1 access review sign-off (REVIEW-131)
    - 2026-06-29 Q2 access review sign-off (REVIEW-158)

### Changes

- CH-1: Peer review and approval before every production release (Security)
  - Owner: Platform lead
  - Design: documented in Change management procedure v2, approved 2025-10-06
  - Policy or procedure — human confirmation recorded
  - Operating evidence: 0 dated records inside the review period, 0 outside

### Incidents

- IN-1: Incidents are recorded, triaged and reviewed afterwards (Security)
  - Owner: not recorded
  - Design: not documented
  - Operating evidence: 1 dated record inside the review period, 0 outside
    - 2026-02-11 Post-incident review for a delayed-notification incident (INC-007)

### Backups

- BK-1: Daily database backups with a restore rehearsal every quarter (Availability)
  - Owner: Platform lead
  - Design: documented in Backup and restore runbook, approved 2026-07-03, after the review period ended
  - Policy or procedure — human confirmation missing
  - Operating evidence: 1 dated record inside the review period, 1 outside
    - 2026-05-14 Restore rehearsal record (RESTORE-012)
    - 2026-07-08 Restore rehearsal record (RESTORE-013): outside the review period

### Vendor reviews

- VR-1: Annual review of vendors that handle service data (Security)
  - Owner: Security lead
  - Design: documented in Vendor management policy, approval undated
  - Policy or procedure — human confirmation missing
  - Operating evidence: 1 dated record inside the review period, 0 outside
    - 2026-03-12 Example Cloud assurance report reviewed (VENDOR-021)
    - 2026-04-04 Walkthrough with a supplier reviewer (INT-004) · interview — human confirmation missing · context only

## Tasks

- Assign an owner for the production database. Owner: Platform lead. Status: open, due 2026-06-15, 30 days overdue as of 2026-07-15
- Write the incident response procedure. Owner: not recorded. Status: open, due 2026-08-01
- Export release approvals for the review period. Owner: Platform lead. Status: open, due 2026-07-14, 1 day overdue as of 2026-07-15
- Approve the vendor management policy. Owner: Security lead. Status: open, no due date
- Enable quarterly access review reminders. Owner: Security lead. Status: done

## Recurring evidence and population coverage

First-party counts and sample references only. Source completeness and sample selection were not independently checked. Each review is due at window end.

### Joiner access · monthly · Identity lead

- 2026-01-01 to 2026-01-31 — review recorded
  - Source HR-JAN · 2026-01-01 to 2026-01-31 · population 2 · reconciled true · target 2 · reviewed 2026-01-31
  - Submitted samples (2) — JOIN-1, JOIN-2
- 2026-02-01 to 2026-02-28 — unknown coverage, missing window, missed review
- 2026-03-01 to 2026-03-31 — no activity
  - Source HR-MAR · 2026-03-01 to 2026-03-31 · population 0 · reconciled true · target 0 · reviewed 2026-03-31
- 2026-04-01 to 2026-04-30 — unknown coverage, unknown population
  - Source HR-APR · 2026-04-01 to 2026-04-30 · population 0 · reconciled false · target 0 · reviewed 2026-04-30
- 2026-05-01 to 2026-05-31 — unknown coverage, partial sample
  - Source HR-MAY · 2026-05-01 to 2026-05-31 · population 3 · reconciled true · target 2 · reviewed 2026-05-31
  - Submitted samples (1) — JOIN-3
- 2026-06-01 to 2026-06-30 — unknown coverage, late evidence
  - Source HR-JUN · 2026-06-01 to 2026-06-30 · population 1 · reconciled true · target 1 · reviewed 2026-07-02
  - Submitted samples (1) — JOIN-4

### Leaver access · quarterly · Identity lead

- 2026-01-01 to 2026-03-31 — unknown coverage, duplicate sample, partial sample
  - Source EXITS-Q1 · 2026-01-01 to 2026-03-31 · population 2 · reconciled true · target 2 · reviewed 2026-03-31
  - Submitted samples (2) — EXIT-1, EXIT-1
- 2026-04-01 to 2026-06-30 — no activity
  - Source EXITS-Q2 · 2026-04-01 to 2026-06-30 · population 0 · reconciled true · target 0 · reviewed 2026-06-30

### Change approvals · quarterly · Platform lead

- 2026-01-01 to 2026-03-31 — unknown coverage, partial sample
  - Source MERGES-Q1 · 2026-01-01 to 2026-03-31 · population 30 · reconciled true · target 3 · reviewed 2026-03-31
  - Submitted samples (2) — CHANGE-1, CHANGE-2
- 2026-04-01 to 2026-06-30 — unknown coverage, unknown population, missed review, partial sample
  - Source MERGES-Q2 · 2026-04-01 to 2026-06-30 · population 14 · reconciled false · target 2 · reviewed unknown

### Training · annually · People lead

- 2026-01-01 to 2026-06-30 — review recorded
  - Source TRAINING-H1 · 2026-01-01 to 2026-06-30 · population 8 · reconciled true · target 2 · reviewed 2026-06-30
  - Submitted samples (2) — COURSE-1, COURSE-2

### Incidents · quarterly · On-call lead

- 2026-01-01 to 2026-03-31 — review recorded
  - Source LOG-Q1 · 2026-01-01 to 2026-03-31 · population 1 · reconciled true · target 1 · reviewed 2026-03-31
  - Submitted samples (1) — INC-007
- 2026-04-01 to 2026-06-30 — no activity
  - Source LOG-Q2 · 2026-04-01 to 2026-06-30 · population 0 · reconciled true · target 0 · reviewed 2026-06-30

### Restores · quarterly · Platform lead

- 2026-01-01 to 2026-03-31 — unknown coverage, missing window, missed review
- 2026-04-01 to 2026-06-30 — review recorded
  - Source DRILLS-Q2 · 2026-04-01 to 2026-06-30 · population 1 · reconciled true · target 1 · reviewed 2026-06-30
  - Submitted samples (1) — RESTORE-012

### Supplier oversight · annually · Security lead

- 2026-01-01 to 2026-06-30 — unknown coverage, partial sample
  - Source SUPPLIERS-H1 · 2026-01-01 to 2026-06-30 · population 3 · reconciled true · target 3 · reviewed 2026-06-30
  - Submitted samples (1) — VENDOR-021

## Change history

- 2026-02-10 · release · CH-1 · CHANGE-1 — Added asynchronous delivery updates.
- 2026-05-14 · procedure · BK-1 · RESTORE-012 — Revised the restore checklist after a rehearsal.

## Exceptions

- CH-1 · EX-01 · 2026-02-10 until 2026-02-17 (exclusive) · expired · approver Engineering lead — Emergency release pending second review.

## Suggested owner tasks

- Platform lead · Confirm the design for BK-1 · due 2026-07-15
- Security lead · Confirm the design for VR-1 · due 2026-07-15
- Security lead · Confirm the interview for VR-1 dated 2026-04-04 · due 2026-07-15
- Identity lead · Reconcile Joiner access for 2026-02-01 to 2026-02-28 (unknown coverage, missing window, missed review) · due 2026-02-28
- Identity lead · Reconcile Joiner access for 2026-04-01 to 2026-04-30 (unknown coverage, unknown population) · due 2026-04-30
- Identity lead · Reconcile Joiner access for 2026-05-01 to 2026-05-31 (unknown coverage, partial sample) · due 2026-05-31
- Identity lead · Reconcile Joiner access for 2026-06-01 to 2026-06-30 (unknown coverage, late evidence) · due 2026-06-30
- Identity lead · Reconcile Leaver access for 2026-01-01 to 2026-03-31 (unknown coverage, duplicate sample, partial sample) · due 2026-03-31
- Platform lead · Reconcile Change approvals for 2026-01-01 to 2026-03-31 (unknown coverage, partial sample) · due 2026-03-31
- Platform lead · Reconcile Change approvals for 2026-04-01 to 2026-06-30 (unknown coverage, unknown population, missed review, partial sample) · due 2026-06-30
- Platform lead · Reconcile Restores for 2026-01-01 to 2026-03-31 (unknown coverage, missing window, missed review) · due 2026-03-31
- Security lead · Reconcile Supplier oversight for 2026-01-01 to 2026-06-30 (unknown coverage, partial sample) · due 2026-06-30
- Engineering lead · Check resolution of exception EX-01 · due 2026-02-17

## Gaps to work on

### Missing owners (4)

- System Production database has no owner.
- Vendor Example Pager has no owner.
- Control IN-1 has no owner.
- Task Write the incident response procedure has no owner.

### Design and operating evidence (6)

- Control CH-1: the design is documented but there is no dated operating evidence inside the review period.
- Control IN-1: operating evidence is recorded but the design is not documented.
- Control BK-1: design needs human confirmation.
- Control VR-1: the design document has no approval date.
- Control VR-1: design needs human confirmation.
- Control VR-1: interview dated 2026-04-04 needs human confirmation.

### Out-of-period evidence (4)

- Vendor Example Mailer: review dated 2025-09-02 is outside the review period.
- Control AR-1: evidence dated 2025-12-18 is outside the review period.
- Control BK-1: design approval dated 2026-07-03 is after the review period ended.
- Control BK-1: evidence dated 2026-07-08 is outside the review period.

### Population and review gaps (9)

- Joiner access ending 2026-02-28 — unknown coverage, missing window, missed review.
- Joiner access ending 2026-04-30 — unknown coverage, unknown population.
- Joiner access ending 2026-05-31 — unknown coverage, partial sample.
- Joiner access ending 2026-06-30 — unknown coverage, late evidence.
- Leaver access ending 2026-03-31 — unknown coverage, duplicate sample, partial sample.
- Change approvals ending 2026-03-31 — unknown coverage, partial sample.
- Change approvals ending 2026-06-30 — unknown coverage, unknown population, missed review, partial sample.
- Restores ending 2026-03-31 — unknown coverage, missing window, missed review.
- Supplier oversight ending 2026-06-30 — unknown coverage, partial sample.

### Overdue tasks (2)

- Task Assign an owner for the production database: due 2026-06-15, 30 days overdue as of 2026-07-15.
- Task Export release approvals for the review period: due 2026-07-14, 1 day overdue as of 2026-07-15.

### Other gaps (4)

- Optional category Confidentiality is in scope but no control is recorded for it.
- Vendor Example Pager has no dated review.
- Task Approve the vendor management policy has no due date.
- Exception EX-01 expired on 2026-02-17. Confirm remediation.

An empty list means the input shows no gap of that kind. It does not mean a control works.

## Private package lookup

Keep this key with this worksheet revision. Never send it with the ZIP. System and provider numbers follow input order.

- Item-001 — AR-1
- Item-002 — CH-1
- Item-003 — IN-1
- Item-004 — BK-1
- Item-005 — VR-1

- Role-001 — Platform lead
- Role-002 — Product engineering lead
- Role-003 — Security lead
- Role-004 — Identity lead
- Role-005 — People lead
- Role-006 — On-call lead
- Role-007 — Engineering lead

- Ref-001 — Access control policy v3
- Ref-002 — REVIEW-104
- Ref-003 — REVIEW-131
- Ref-004 — REVIEW-158
- Ref-005 — Change management procedure v2
- Ref-006 — INC-007
- Ref-007 — Backup and restore runbook
- Ref-008 — RESTORE-012
- Ref-009 — RESTORE-013
- Ref-010 — Vendor management policy
- Ref-011 — VENDOR-021
- Ref-012 — INT-004
- Ref-013 — HR-JAN
- Ref-014 — JOIN-1
- Ref-015 — JOIN-2
- Ref-016 — HR-MAR
- Ref-017 — HR-APR
- Ref-018 — HR-MAY
- Ref-019 — JOIN-3
- Ref-020 — HR-JUN
- Ref-021 — JOIN-4
- Ref-022 — EXITS-Q1
- Ref-023 — EXIT-1
- Ref-024 — EXITS-Q2
- Ref-025 — MERGES-Q1
- Ref-026 — CHANGE-1
- Ref-027 — CHANGE-2
- Ref-028 — MERGES-Q2
- Ref-029 — TRAINING-H1
- Ref-030 — COURSE-1
- Ref-031 — COURSE-2
- Ref-032 — LOG-Q1
- Ref-033 — LOG-Q2
- Ref-034 — DRILLS-Q2
- Ref-035 — SUPPLIERS-H1
- Ref-036 — EX-01
