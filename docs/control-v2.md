# Control engine v2 contract

`internal/controlv2` is a pure Go library: no I/O, no clock reads. Callers pass
the evaluation time to `Evaluate(input, now)`.

## Inputs

- **Control**: stable versioned `id` (`ns.name@vN`, e.g. `repo.lockfile@v1`;
  change the version when semantics change), `title`, required `owner`,
  `remediation`, optional `applies_to` platforms (empty means all) and a
  positive `max_age` freshness window.
- **Observation**: `control_id`, `result` (`pass`, `fail`, `partial`,
  `unknown`), `source` provenance (`provider` and `revision`, both required),
  `observed_at` (not in the future) and optional `expires_at`.
- **Exception**: `control_id`, required `reason` and `approver`, `granted_at`
  and `expires_at`, with a lifetime greater than zero and at most 90 days.

Invalid input returns an error listing every problem and no outcomes.

## Evaluation

One outcome per control, sorted by ID, so the JSON is byte-stable.

| Status | When |
| --- | --- |
| `not_applicable` | Platform not in `applies_to` |
| `unknown` | No observation, or every observation is stale, or the worst fresh result is `unknown` |
| `verified` | Fresh observations all pass |
| `partial` / `failed` | Worst fresh result is partial / fail |
| `accepted_risk` | Not verified, and an exception is active |

- Fresh means `now < observed_at + max_age` and, when set, `now < expires_at`.
  At the boundary the observation is stale, so a missing or stale observation
  can never pass.
- Conflicting fresh results: the worst wins (fail > partial > unknown > pass),
  `conflict` is true and `evidence` names the winning observation.
- An exception is active when `granted_at <= now < expires_at`. It changes
  `status` to `accepted_risk` only; `underlying` keeps the real status and
  `remediation` stays set, so failures are never hidden.
