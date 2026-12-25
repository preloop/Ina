# Private engagement brief ENG-2026-001

**Prepared by the owner · Not a consent · Confidential**

As of 2026-06-09T10:00:00Z. **No testing is authorized at this time:** consent recorded; the next window opens on 2026-06-15.
Only the owner's signed consent authorizes testing. Compare its key
fingerprint, d74ff69fce0f0faf, over a second channel. Ina ran no test and sent nothing.

- Owner: Example Parcel Operator (fictional), represented by the Head of engineering
- Provider: Example Testing Cooperative (fictional), reviewer role Lead reviewer
- Service: Parcel tracking service
- Test window: 2026-06-15 through 2026-06-26 (UTC days)
- Retest window: 2026-07-20 through 2026-07-31

## Scope

| Target | Kind | Name | Environment | Third-party permission |
| --- | --- | --- | --- | --- |
| T-1 | HTTP API | api.tracking.example.test | Staging copy with synthetic parcels | Not needed, owner hosted |
| T-2 | Web application | console.tracking.example.test | Staging copy with synthetic parcels | HOST-4 hosting provider permission |
| T-3 | Database configuration review | Tracking database in staging | Read-only configuration export | Not needed, owner hosted |

## Out of scope

- Anything not listed under scope
- Payment provider sandbox
- Production systems and customer records
- Marketing site and office IT

## Restrictions

- No denial of service or load testing
- No social engineering or physical access

## Emergency contacts

| Party | Role | Channel | Hours |
| --- | --- | --- | --- |
| owner | Duty engineer | duty@tracking.example.test | All hours in both windows |
| provider | Test coordinator | coordinator@testing.example.test | 08:00 to 18:00 UTC |

Stop at once if either party reports an incident or the owner revokes consent.

## Handling and return

- Confidentiality terms: NDA-3 mutual confidentiality agreement
- Delete or return working copies by 2026-09-30, subject to recorded legal holds.
- Sign each delivery and each retest decision with the reviewer key whose
  fingerprint is bcf215e803a9d714.
- Refer to evidence by label and SHA-256. Send no secrets or customer data.
