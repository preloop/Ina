# Buyer summary of an independent security assessment

**Synthetic example · Independent results, summarized by the owner · Draft for approval**

The service owner prepared this summary as of 2026-07-24. An outside provider did
the testing and signed the deliveries behind the counts. The provider has not
signed this summary. Ina ran no test and results from Ina's own checks are not
included.

## What was assessed

| Item | Recorded |
| --- | --- |
| Provider | Example Testing Cooperative (fictional) |
| Scope | Staging copies of the tracking API, the web console and the database configuration |
| Outside the scope | Production systems, customer records, the marketing site and office IT |
| Testing dates | 2026-06-15 through 2026-06-24 |
| Method named by the provider | OWASP WSTG 4.2 |
| Coverage | 2 of 3 targets in the current scope |

## Findings by severity and status

| Severity | Open | Disputed | Retest scheduled | Closed | Withdrawn | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Critical | 0 | 0 | 0 | 0 | 0 | 0 |
| High | 1 | 0 | 0 | 1 | 0 | 2 |
| Medium | 1 | 1 | 1 | 0 | 0 | 3 |
| Low | 0 | 0 | 0 | 0 | 1 | 1 |
| Informational | 0 | 0 | 0 | 0 | 0 | 0 |
| Unrated | 0 | 0 | 0 | 0 | 0 | 0 |
| All | 2 | 1 | 1 | 1 | 1 | 6 |

Closed means the provider's reviewer signed a decision after a retest.
Withdrawn means the reviewer signed a retraction. Every other status is
unresolved, including findings the owner disputes.

## Retest state

| Item | Count |
| --- | ---: |
| Closed on a signed retest decision | 1 |
| Retested and still unresolved | 1 |
| Unresolved with a retest scheduled | 1 |
| Unresolved with a retest overdue | 0 |
| Unresolved with no authorized retest date | 3 |

## Limits

- 1 target(s) in scope have no delivered result. Their state is unknown.
- The provider stated 2 limitation(s) in its signed deliveries. Ask the owner for their text.
- 1 delivery(s) carried import notes, such as incomplete tool runs or undecided results. Ask the owner for them.
- Results cover the tested targets on the testing dates. Later changes and
  anything outside the scope are unknown.
- A count of zero does not show that no weakness exists.
- This is not a certification, a SOC 2 examination or a CPA opinion.
- Ina verified signatures, dates and digests. It did not repeat any test or
  confirm the provider's qualifications.

## Confirm with the provider

Ask the provider to confirm these deliveries through contact details you
obtain yourself.

- Delivery D-1, SHA-256 `92e69ecc80c026655a88b7daf1e2aaf89251e9746e11b69ab88cb29c2770fad4`
- Delivery D-2, SHA-256 `1eacb86d22398e9bce49ede49874d916c0ffeaab5dc462f080f8ab98cb34e5b0`
