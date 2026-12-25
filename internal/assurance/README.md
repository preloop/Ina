# Publishing a security assurance report

`ina-assurance` renders a static report from a public, publisher-reviewed run.
The report presents control gaps, unresolved evidence and observed controls ahead
of the suite transcripts. It keeps assessment and transcript timestamps separate.

## Input format

Supply a UTF-8 JSON object. Every field below is required unless marked optional.
Object field names are case-sensitive. Unknown fields, duplicate fields and
null values are rejected.

| Field | Value |
| --- | --- |
| `public` | Boolean `true`, after reviewing the exact bytes for release. |
| `repo` | `preloop/preloop`. |
| `sha` | Full commit hash. Use 40 lowercase hex digits for the Preloop checkout. Assessed reports also accept 64 lowercase hex digits. Legacy reports accept 40 hex digits in either case. |
| `checked_at` | RFC3339 timestamp for the test record. |
| `steps` | Array of objects with string fields `name`, `command`, `status` and `output`. Status is `passed`, `failed` or `unknown`. Include the actual executed command and full approved output. |
| `findings`, `limitations` | Arrays of strings. Use them for operator observations and scope limits. An empty array is allowed. |
| `assessment` | Optional object in the format below. Omit the field for a legacy run. |

An assessment from the pinned OSS checkout uses the following wire fields.

| Field | Value |
| --- | --- |
| `repo`, `sha` | Must exactly match the outer run. Confirm the full lowercase SHA and clean checkout before assigning the public repository slug. |
| `dirty` | `no` for the verified clean checkout. The schema also accepts `yes` and `unknown`, which are disclosed in the report. |
| `time` | Assessment timestamp in RFC3339 UTC. Preserve this even when it differs from `checked_at`. |
| `harness` | `builtin` for the deterministic checkout checks. The schema also accepts `ollama`, `codex` and `claude` as recorded metadata. |
| `model` | `none` for the deterministic checkout checks. Other short ASCII identifiers can contain letters, digits, dots, underscores or hyphens, with an optional colon-delimited version. The limit is 64 bytes. |
| `findings` | Array of objects with string fields `id`, `status`, `evidence` and `action`. IDs are unique lowercase kebab-case. Status is `pass`, `gap` or `unknown`. |

For each finding, supply the observed evidence and an actionable next step for
gaps or uncertain results. Evidence and action are single-line plain language
of up to 300 UTF-8 bytes each. Use public repository-relative references
where useful. Keep raw source, paths outside the checkout, customer details,
credentials, prompts and model output out of the entire submission. Automated
validation catches recognizable private patterns. A publisher must review the
full JSON, including commands and output, for sensitive information that can
only be recognized with context. Validation errors avoid echoing submitted text.
Known pytest case labels from two suites can contain credential-shaped or URL
fixtures. Confirm those labels against test collection from the pinned public
checkout. Keep captured logs and failure bodies free of private material.

Use the suite names and Python test file arguments in
[`suites.go`](suites.go) for the documented Preloop evidence. A display suffix
of the form ` · 24 tests` may follow the name. The report groups other commands
under additional recorded checks and displays their supplied transcript.

Assess the clean checkout separately from collecting the transcript. Include the
observations from the builtin checks and the test outcomes as supplied. A passing
suite applies to its selected cases. An observed control applies to the evidence
in its finding. Both sources are first-party reports tied to one revision.

## Local generation and verification

With an approved input file and a local Ed25519 PKCS#8 PEM signing key:

```sh
go run ./cmd/ina-assurance -input "$APPROVED_INPUT" -out dist/assurance \
  -key "$INA_RELEASE_KEY" -publish
cmp "$APPROVED_INPUT" dist/assurance/run.json
openssl pkeyutl -verify -rawin -pubin -inkey dist/downloads/public.pem \
  -in dist/assurance/run.json -sigfile dist/assurance/run.sig
```

Generate the report after building the release bundle. Use a new or empty output
directory. The four output files are `index.html`, `assurance.css`, `run.json`
and `run.sig`. The signature covers the original JSON bytes, including whitespace
and the optional assessment. Authenticate the public key separately. The HTML
is a reading view. Signature verification establishes publisher and byte
integrity, while test execution and finding accuracy require their own evidence.
