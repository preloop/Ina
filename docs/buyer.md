# Reading Preloop evidence by buyer question

`ina-evidence` turns a public assurance run into one offline HTML page for a
person evaluating Preloop. It reads the same JSON as
[`ina-assurance`](../internal/assurance/README.md) and arranges the recorded
test suites under four questions.

| Question | Suites it draws on |
| --- | --- |
| Account isolation | account isolation |
| Permissions | approval permissions, session write permissions |
| Credential handling | mcp credential masking, gateway text redaction, sensitive data redaction |
| Execution controls | execution controls, flow approval policy, external approvals |

## Usage

```sh
go run ./cmd/ina-evidence -input run.json -out evidence.html
```

The command makes no network request and needs no signing key. It writes the
page to standard output when `-out` is omitted and refuses to replace an
existing file. Open the page from disk. It has inline styles, no scripts and no
links or other external assets.

## What the page says

The page opens with a first-party label, the repository, the full revision and
the timestamp of the test record. Each question then has three lists.

- **Observed** states what the recorded suites showed, such as how many
  selected cases passed or that a suite failed.
- **Unknown** lists what the run leaves open: an expected suite with no record,
  an unknown result, cases that were skipped, deselected or expected to fail,
  a transcript that mentions mocks or other test doubles, a transcript with no
  pytest result lines, and a passed status that the transcript contradicts.
- **Evidence needed next** names what to ask for, including the limits of each
  recorded suite and evidence about the deployed system that tests cannot give.

Under each question, **Underlying output** expands to the recorded command and
the full transcript of each suite. Steps that map to no question appear under
other recorded checks. Publisher findings and limitations appear as supplied.

A question is headed by one of these results.

| Result | Meaning |
| --- | --- |
| Failing cases recorded | At least one suite for the question is recorded as failed. |
| No evidence in this run | No suite for the question was recorded. |
| Evidence incomplete | A suite is missing or has an unknown result. |
| Observed in selected tests, with open items | Every suite passed and the transcripts leave items unknown. |
| Observed in selected tests | Every suite passed and no open item was detected. |

## Limits

The publisher runs these suites against its own source revision. The page is
first-party evidence. It is not an independent audit and says nothing about a
deployed system. A passing suite shows that the selected cases passed at that
revision. It is not production assurance, and the page never words it as such.

The renderer checks that the input declares `public: true`, names
`preloop/preloop`, and carries a full commit hash, an RFC3339 timestamp and
valid step statuses. It does not verify the signature, repeat the private
material scan or show the optional assessment. Use `ina-assurance` and the
[verification steps](client.md#verify-distribution-files) for those. Error messages do not
repeat input text.

Mock detection is a word match on `mock`, `monkeypatch`, `stub` and `fake` in
the command and transcript. It can flag a suite that only names a test that
way, and it cannot see a test double that the transcript does not mention.

Transcripts are HTML-escaped. Terminal control sequences and invisible format
characters are replaced with U+FFFD.

## Fixtures

`internal/buyer/testdata` holds two synthetic runs. `complete.json` records
every expected suite as passed. `gaps.json` has missing suites, a skipped case,
a mock reference, a failed suite, an unknown result and markup in a transcript.
Neither records a real test run.
