# Inspect coding agent configuration

Run from the repository root with Ina installed. The sample contains a broad
tool grant, an HTTP endpoint and a broken instruction link.

```sh
ina agents testdata/agents
ina agents testdata/agents --json
reports=$(mktemp -d)
ina agents testdata/agents --repository --out "$reports"
```

Replace `testdata/agents` with a checkout you can inspect. The default command
reads only selected paths there. It never runs a coding agent, a hook, an MCP
server or an instruction. No network request or upload occurs by default.
Use a stable tree and an existing private output parent outside Git.
`--out` creates a fresh owner-only directory with `catalog.json`,
`catalog.html` and `catalog.pdf`. The console shows selected rows. JSON and
saved reports also identify every manual, unimplemented and out-of-scope
control. `--repository` adds [fixed-path records](inventory.md) and the
built-in recursive review without launching Git, a model or a project script.

**Configuration is first-party evidence.** A pass covers the named signal
at inspection time. Effective settings can depend on inheritance, command
flags and managed policies. A setting cannot prove what an agent did, which
requests a human approved, where data went or whether logs were retained.
The [catalog](catalog.md) gives the coverage denominator and the checks
that need separate evidence.

## What Ina reads

| Harness | Selected checkout paths |
|---|---|
| Claude Code | `.claude/settings.json`, `.claude/settings.local.json`, `.claude/managed-settings.json`, `.claude.json`, `CLAUDE.md`, `CLAUDE.local.md`, `.claude/CLAUDE.md`, `.claude/rules/*.md` |
| Codex | `.codex/config.toml`, `AGENTS.md` and `AGENTS.override.md` at the root or in `.codex/` |
| Cursor | `.cursorrules`, `.cursor/rules/*.mdc`, `.cursor/rules/*.md`, `.cursor/mcp.json` |
| GitHub Copilot | `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md`, `.github/agents/*.agent.md`, `.vscode/mcp.json`, `.copilot/mcp-config.json`, `.copilot/copilot-instructions.md` |
| Generic MCP | `.mcp.json`, `mcp.json`, `.mcp/config.json` |

`--user` asks for a full line containing `yes` before reading any wider
configuration. Declining or ending input cancels the command. This adds
user-level settings, instructions and MCP files under the corresponding
harness directories in the home directory, user `.claude.json`, `.mcp.json`,
`mcp.json`, `.config/mcp/config.json` and VS Code user MCP files. It also
checks `managed-settings.json`, `managed-settings.d/*.json` and `CLAUDE.md`
under `/etc/claude-code` on Linux or `/Library/Application Support/ClaudeCode`
on macOS. Ina does not inspect system policy stores or authentication files.

Ina checks direct children of the listed rule directories. It skips symbolic
links, multiply linked files, nested repositories and special files. It limits
configuration reads to 1 MiB per file, 8 MiB total, 128 directory entries
per group and 128 servers per map. Duplicate JSON keys, unsupported syntax
or an unreadable input make positive configuration results unknown. Explicit
adverse signals still count. Codex support covers simple assignments, tables,
quoted strings, booleans, integers, single-line string arrays and simple
inline string maps. Multi-line TOML and JSON with comments are unsupported.

## Reading the checks

| ID | Evidence |
|---|---|
| AIG-06 | Unrestricted tool grants such as `Bash(*)`, blanket MCP auto-approval and recognized bypass flags |
| AIG-07 | HTTP versus HTTPS in MCP URLs. A local command alone leaves transport unknown. |
| AIG-08 | Inline versus referenced credential fields in settings and MCP servers |
| AIG-09 | Recognized Claude hook handlers or a gateway base URL in inspected settings. Verify logging and routing separately. |
| AIG-10 | Claude default or plan mode and Codex approval settings other than never. Inspect which requests actually require review. |
| AIG-11 | Nonempty instructions or rules for each recognized harness |
| AIG-12 | Local `@path` and inline Markdown targets relative to an instruction file, or supported Codex instruction paths relative to the selected root |
| AIG-13 | Codex read-only or workspace-write sandbox mode versus full access |
| AIG-14 | Optional linked decisions from one supplied synthetic or test trace |

Ina inspects known keys only. It reports fixed paths, ordinals in sorted
maps and counts. Custom names, URLs, credential values, commands and
instruction contents stay out of output. Environment and header values and
URL query values are treated conservatively as potential credentials. The
parser recognizes common direct token fields, URL user information, selected
credential arguments, environment-key fields and references such as
`${NAME}`, `${env:NAME}` and `${input:NAME}`. It never resolves variables.
Check ambiguous cases locally. Unrecognized fields, free text and embedded
shell commands are outside this check.

Reference checks use file metadata only. External URLs, code examples and
fragments are skipped. Parent traversal, ambiguous paths and unsafe targets
cannot establish absence. Up to 256 references per instruction file are
considered. No supported targets leaves AIG-12 unknown.

## Owners and exceptions

Pass `--policy FILE` with a JSON document up to 64 KiB. Use catalog IDs,
`team-N` or `role-N` aliases with one to six digits starting at 1, and
`temporary`, `migration` or `compensating-control` as the reason. Keep the
actual approval record separately. For example, this exception lasts a week.

```json
{
  "owners": {"AIG-06": "team-2"},
  "exceptions": [{
    "control_id": "AIG-06",
    "reason": "migration",
    "approver": "role-1",
    "granted_at": "2026-12-25T00:00:00Z",
    "expires_at": "2027-01-01T00:00:00Z"
  }]
}
```

Exceptions apply to selected automated controls for at most 90 days. The
catalog status still shows the underlying finding. The engine's
`outcome.status` shows `accepted_risk` while the exception is active.

## Separate behavior evidence

```sh
ina agents testdata/agents --sample testdata/governance/demo.json \
  --revision 0123456789abcdef0123456789abcdef01234567
```

Use a [sanitized sample](governance.md) and a declared 40-digit lowercase
commit. The sample must bind the read, held write, distinct approval and
release to one policy. Missing, mismatched, future or stale decisions
leave AIG-14 unknown. The synthetic example expires eight days after its
first decision. This check never changes a configuration result.

## Optional scanners

```sh
ina agents . --scanners
ina agents . --scorecard github.com/OWNER/REPOSITORY --network
```

Install tools separately in `~/.local/bin` or `/usr/local/bin`. Ina applies
the same account, ownership, permission, Git boundary and resolved-target
checks as for Claude Code. A PATH match alone cannot authorize execution.
Only use trusted tools. Each runs in a new temporary directory with an
isolated HOME, system PATH, no inherited credentials and a 60-second timeout.

- `--scanners` runs gitleaks in directory mode against the working tree,
  using its default rules and a dedicated findings exit code. Git history
  is excluded. It also runs zizmor offline on direct workflow YAML files
  with strict collection, ignores disabled and JSON v1 output. No eligible
  workflow set leaves CHG-10 unknown.
- Scorecard requires the target, `--network` and a separate typed confirmation
  after the preview. Only name a public GitHub repository. The public target
  and connection metadata are exposed to the remote service. Ina supplies
  no checkout data, account token or inferred remote. The Branch-Protection
  check must return 10/10 to pass that signal. Confirm target identity
  separately. A tool requiring authentication can return unknown.

Only status and bounded summaries enter reports. Missing or incompatible
tools, errors and unusable results yield unknown. No scanner installation
is needed for any built-in check.

## Check a control-v2 file directly

```sh
ina controls check -input testdata/controls/demo.json
```

Supply one [control-v2 input](control-v2.md) as JSON up to 1 MiB. The top-level
fields are `platform`, `controls`, `observations` and `exceptions`. Use a
nonempty control list, short public owner aliases and integer nanoseconds for
`max_age` (86400000000000 for one day). Dates use RFC3339. Unknown fields,
duplicate keys and invalid engine input are rejected without echoing the
file. Only IDs, outcomes, owners and expiries are printed. The demo is
time-dependent. An expired observation cannot pass. An excepted result
shows both the underlying state and the exception expiry. Partial and
inapplicable observations keep their engine labels.

Both commands return 0 after a successful evaluation, including gaps,
2 for invalid input or missing consent and 5 for output failure.
