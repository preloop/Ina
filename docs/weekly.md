# Weekly evidence replay

Run the standalone command with one JSON object on stdin and no arguments.
It reads no clock, repository, or network state. Replay the synthetic examples
from the repository root with Go installed.

```sh
for name in weekly rollback; do
  go run ./cmd/ina-weekly < "cmd/ina-weekly/testdata/$name.json" |
    diff -u "cmd/ina-weekly/testdata/$name.out.json" -
done
```

[Weekly input](../cmd/ina-weekly/testdata/weekly.json) covers a complete
review, partial samples, an expired record and missing evidence.
[Rollback input](../cmd/ina-weekly/testdata/rollback.json) changes the deployed
digest. The release becomes unknown and the access exception remains visible.

## Input and output

Supply a service ID in `service`, a Monday date (`YYYY-MM-DD`) in `week`, a
UTC timestamp in `as_of`, and a `controls` array. The week may start as late
as the date of evaluation. Each control needs a unique `id`. Both kinds of ID
match `[a-z][a-z0-9_-]{0,63}`. Timestamps use RFC 3339 with a final `Z` and
up to nine fractional digits.

A successful run prints one JSON line with `service`, `week`, `as_of`,
`artifact_verified`, and `controls`. Each control contains only `id` and
`status`, sorted by ID. Invalid envelopes, duplicate keys or IDs, extra fields,
wrong types and trailing input fail with a nonzero exit and empty stdout.
Treat a failed run separately from a successful assessment with unknowns.

## Decision rules

- `artifact_verified` requires both `oss_sha` and `ee_sha` to contain exactly
  40 hexadecimal digits. The `tested_digest` and `deployed_digest` strings
  must match exactly and use `sha256:` followed by 64 hexadecimal digits.
  This checks consistency of supplied references. Authentication of those
  references belongs upstream.
- Missing, null or empty evidence yields `unknown`. Require nonblank
  `claim`, `owner` and `environment`, a SHA-256 `evidence_hash`, a valid
  `observed_at` no later than `as_of`, and `expires_at` after observation.
  Counts are integers. Require a positive `sample` no larger than
  `population`. Zero records cannot demonstrate a successful review.
- A `result` of `met` requires every record in the sample
  (`sample == population`). An `exception` can be established by a partial
  sample. Other results stay `unknown`.
- For qualifying evidence, expiry at or before `as_of` or observation before
  the requested week yields `stale`. Observations from the following Monday
  onward cannot establish coverage and otherwise yield `unknown`.
- Current in-week exceptions survive a missing or mismatched release link.
  All environments require verified artifact references for `met`.
  Otherwise the status is `unknown`.

The caller supplies each snapshot and manages scheduling, retries and approvals.
