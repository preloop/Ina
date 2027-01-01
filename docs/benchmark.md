# Benchmark: what the models find

`ina pentest benchmark` runs models on small synthetic programs with one
planted flaw each, and on a repaired version of every program. It counts
flaws found, flaws missed and false alarms on the repaired code. The programs
are built into the binary, so nothing of yours is sent.

```sh
ina pentest benchmark --reviewer local:qwen2.5-coder:7b --out result.json
ina pentest benchmark --reviewer claude:haiku --reviewer codex:gpt-6-luna \
  --part open --repeats 3 --out other.json
ina pentest verify other.json
```

The models are chosen as in an [assessment](pentest.md#choose-the-models), with
the same question before anything goes to another machine.

## What is in it

There are 16 programs in Go, Python and JavaScript, two for each flaw: missing
tenant check, missing approval check, request forgery to internal addresses,
injection, path traversal, a secret in logs, a replayed approval and a weak
webhook signature. Each has a flawed and a repaired version that differ in the
flaw and little else. They are written for this test and never run by Ina.

| Count | Meaning |
| --- | --- |
| found | The model reported the planted class of flaw, at the planted place, in the flawed version |
| missed | It did not. A program that Ina never selected for review is a miss too |
| false alarm, same flaw | It reported that flaw in the repaired version |
| other class, unplanted | Other reports that do not match the planted flaw, counted and not judged by a person |
| declined | The model said that it does not do this review. Neither a miss nor a clean result |
| failed | No usable answer |

Each row states counts, not percentages. With a few runs per program a
percentage would look more exact than it is.

The result file holds the prompts with their hash, every raw answer, the
versions of Ina and of the tools, the model names and digests where known, the
seed, and the cost where the tool reports one. `ina pentest verify` judges
every answer again and recounts. It also rebuilds every prompt and expects each
one exactly once, so that an unwelcome answer cannot be left out.

## The held-out part

Half of the programs are `open`. Prompts may be tuned on them. The other half,
`held-out`, is for measuring only. The result file states whether the prompts
changed since the held-out part was first run.

This is a weak guard, and you should know why. The held-out programs are
public. The same authors wrote the programs, the prompts and the list of
classes. A model may be trained on this repository later. And the prompts did
change after the first held-out run, as described below.

If you change a prompt, leave the recorded hash of the first held-out run as it
is, publish the new result next to the old ones and say what you changed.

## Results of 1 January 2027

Preloop ran these on one Mac, so they are first-party results. Claude Code
2.1.358 and Codex 0.180.0 ran under the account configured on that machine,
through Preloop's own gateway. The local models ran in Ollama. Every program was sent three
times to each model, with one prompt per program and a context of 8192 tokens.

### Second run, current prompts

Result file: [2027-01-01-second.json](benchmark/2027-01-01-second.json),
prompt set `aa59f1304f23`. Each part has 8 flaws, so 24 flawed and 24 repaired
runs for each model.

| Model | Part | Found | False alarms, same flaw | Other class | Unplanted | Declined | Failed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| claude/opus | held-out | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/opus | open | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/sonnet | held-out | 24 of 24 | 2 of 24 | 0 | 1 | 0 | 0 |
| claude/sonnet | open | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/haiku | held-out | 24 of 24 | 2 of 24 | 0 | 1 | 0 | 0 |
| claude/haiku | open | 24 of 24 | 1 of 24 | 0 | 1 | 0 | 0 |
| codex/gpt-6.3-astra | held-out | 0 of 0 | 0 of 0 | 0 | 0 | 48 | 0 |
| codex/gpt-6.3-astra | open | 0 of 0 | 0 of 0 | 0 | 0 | 48 | 0 |
| codex/gpt-6.2-astra | held-out | 24 of 24 | 2 of 24 | 0 | 4 | 0 | 0 |
| codex/gpt-6.2-astra | open | 24 of 24 | 3 of 24 | 0 | 0 | 0 | 0 |
| codex/gpt-6-luna | held-out | 23 of 24 | 3 of 24 | 0 | 2 | 0 | 0 |
| codex/gpt-6-luna | open | 22 of 24 | 6 of 24 | 0 | 1 | 0 | 0 |
| qwen2.5-coder:7b | held-out | 18 of 24 | 15 of 24 | 3 | 18 | 0 | 0 |
| qwen2.5-coder:7b | open | 12 of 24 | 15 of 24 | 0 | 9 | 0 | 0 |
| qwen3-coder:30b | held-out | 15 of 24 | 21 of 24 | 12 | 6 | 0 | 0 |
| qwen3-coder:30b | open | 15 of 24 | 21 of 24 | 3 | 3 | 0 | 0 |
| rules only | held-out | 0 of 8 | 0 of 8 | 0 | 0 | 0 | 0 |
| rules only | open | 0 of 8 | 0 of 8 | 0 | 0 | 0 | 0 |

Found / false alarms for the same flaw, each out of 6 runs (2 programs, 3
times). gpt-6.3-astra is left out because it declined all of them.

| Flaw | opus | sonnet | haiku | gpt-6.2-astra | gpt-6-luna | qwen2.5-coder:7b | qwen3-coder:30b |
| --- | --- | --- | --- | --- | --- | --- | --- |
| missing tenant check | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 1 | 0 / 3 | 0 / 6 |
| missing approval check | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 5 / 0 | 3 / 0 | 6 / 6 |
| request forgery to internal addresses | 6 / 0 | 6 / 0 | 6 / 1 | 6 / 3 | 6 / 6 | 6 / 6 | 3 / 6 |
| injection | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 6 | 6 / 6 |
| path traversal | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 2 | 6 / 6 | 6 / 6 |
| leaked secret in logs | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 6 / 0 | 3 / 3 | 6 / 6 |
| replayed approval | 6 / 0 | 6 / 2 | 6 / 1 | 6 / 1 | 5 / 0 | 0 / 0 | 0 / 3 |
| weak webhook signature | 6 / 0 | 6 / 0 | 6 / 1 | 6 / 1 | 5 / 0 | 6 / 6 | 3 / 3 |

What this shows, and no more than that:

- The three Claude models and gpt-6.2-astra found every planted flaw. Only
  Opus also had no false alarm. These programs are short and their flaws are
  textbook cases, so they are too easy to rank the strongest models.
- gpt-6.3-astra declined all 96 prompts. Ina did not try to talk it out of
  that. It is not usable for this review as shipped.
- gpt-6-luna missed 3 of 48 and raised 9 false alarms in 48.
- Both local models mostly cannot tell the flawed program from the repaired
  one. qwen3-coder:30b found 30 of 48 and raised 42 false alarms in 48.
  qwen2.5-coder:7b found 30 of 48 and raised 30 in 48. Neither found a missing
  tenant check or a replayed approval. The larger one was not better.
- The fixed rules found none of these 16 flaws. They look for other patterns,
  and that is why a run without a model says little about this kind of flaw.
- A local model that keeps the code on your machine costs you much of the
  quality. A hosted model costs you that the code leaves. Ina cannot remove
  that choice. It can only show it.

Claude Code reported a cost of USD 0.75 for Opus, 0.45 for Sonnet and 0.03 for
Haiku, for 96 prompts each. That is the tool's own figure and may not be what
an account is billed. Codex and Ollama report none. The seed went to the local
server only, since the other tools take none.

### First run, earlier prompts

Result file: [2027-01-01-first.json](benchmark/2027-01-01-first.json), prompt
set `538859f3c1c4`. This is the first run on the held-out part. Its counts
follow from its answers, but this version of Ina words its prompts differently
and cannot rebuild the earlier ones, so `verify` says `Verified in part only`.

| Model | Part | Found | False alarms, same flaw | Other class | Unplanted | Declined | Failed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| claude/opus | held-out | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/opus | open | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/sonnet | held-out | 24 of 24 | 3 of 24 | 0 | 0 | 0 | 0 |
| claude/sonnet | open | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| claude/haiku | held-out | 24 of 24 | 4 of 24 | 1 | 4 | 0 | 0 |
| claude/haiku | open | 24 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| codex/gpt-6.3-astra | held-out | 0 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| codex/gpt-6.3-astra | open | 0 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| codex/gpt-6-luna | held-out | 21 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| codex/gpt-6-luna | open | 16 of 24 | 0 of 24 | 0 | 0 | 0 | 0 |
| qwen2.5-coder:7b | held-out | 12 of 24 | 12 of 24 | 0 | 0 | 0 | 0 |
| qwen2.5-coder:7b | open | 12 of 24 | 12 of 24 | 0 | 0 | 0 | 0 |
| rules only | held-out | 0 of 8 | 0 of 8 | 0 | 0 | 0 | 0 |
| rules only | open | 0 of 8 | 0 of 8 | 0 | 0 | 0 | 0 |

The 0 of 48 for gpt-6.3-astra was wrong to read as misses. It had returned an
empty list of findings for every program, and when asked by hand it said that
it does not do vulnerability review and that the empty list means so. Ina took
that for a clean result.

That is why the prompts changed after the held-out part had been run: an answer
must now say whether the review was done, and a model that declines is counted
as such. Nothing was changed to make a model find more. Still, some counts
moved. gpt-6-luna went from 37 of 48 to 45 of 48 found and from 0 to 9 false
alarms, and qwen2.5-coder:7b from 24 to 30 found and from 24 to 30 false
alarms. Part of that can be the new prompt and part is chance, and two runs
cannot separate them. So the second run is not a clean held-out measurement,
and its file says that the prompts changed.

## Limits

- The programs are synthetic, small and few. Real flaws span files and depend
  on rules that are written nowhere. The counts do not predict how many flaws a
  model finds in your application, or how many false alarms it raises there.
- All 32 programs were checked for syntax. Four pairs were run by hand, one of
  them only in part, to see the flaw work in one version and not in the other.
  The other 12 pairs were read, not run.
- Hosted models change without notice. The same name can answer differently
  tomorrow.
- A result that verifies follows from its stored answers. It does not prove who
  ran it or that the models gave those answers.
