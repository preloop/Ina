# Foundational control catalog

`internal/catalog` ships catalog **1.1.0** with **56 controls** across eight
domains in `internal/catalog/catalog.json`. All 40 original IDs and their check
types are unchanged. The five original AI controls remain manual.

| How Ina can evaluate a control | Count |
|---|---:|
| Automatic checks with adapters | 23 |
| Manual review required | 23 |
| Unknown by design, no adapter for the required external evidence | 10 |

Of the 33 entries labeled automated in the schema, **19** have built-in
checkout checks, **one** uses a supplied decision trace, **two** use optional
offline scanners and **one** requires a separately confirmed public Scorecard
query. The remaining ten are IAM-01/04/05, DAT-02/03, AVL-01/03/04 and
INC-02/03. They need identity, infrastructure or operations data. No adapter
reports a positive result for these ten. A run can have additional unknowns
when evidence is unavailable, expired, unreadable or outside the selected scope.

## What runs

| Evidence source | Catalog IDs | Limit |
|---|---|---|
| Fixed-path scan | SUP-01, CHG-02, INC-06, SUP-03, AVL-06 | Lock record, CI declaration, disclosure file, provenance record and 90-day rehearsal declaration |
| Local review | The same five plus SUP-02, SUP-04 and CHG-06 through CHG-09 | Also checks schedules, external action pins, default reviewers, workflow grants, testing and guide links. The review uses a one-year rehearsal window. |
| Agent configuration | AIG-06 through AIG-13 | Recognized settings, credentials, instruction files and local references |
| Sanitized test sample | AIG-14 | Separate decision evidence tied to a declared revision |
| Optional tools | DAT-05, CHG-10, CHG-01 | gitleaks working tree, zizmor workflow files and a public Scorecard branch protection score |

`ina scan` and `ina ci` keep the signed five-rule pack, schema 1 manifest,
gate, preview and comparison semantics. The private HTML and PDF append
catalog results. A sibling `catalog.json` contains that view. `ina start`
adds private `catalog.json`, `catalog.html` and `catalog.pdf` beside the review
without changing the share payload. [`ina agents ROOT --repository`](agents.md)
combines the 19 built-in checks. Each catalog ID counts once.

Coverage divides in-scope pass and fail results by all in-scope checks,
including unknowns. Manual, excluded, unsupported and unselected checks stay
outside the denominator. The catalog describes first-party signals. For
example, a workflow can show test configuration without proving that the
forge blocks merges. AVL-06 covers a record only. AVL-02 still requires
manual review of the restore test.

- **Stable IDs.** `PFX-NN` (for example `IAM-01`). IDs are never reused or renumbered.
- **References by identifier only.** ASVS 5.0 chapters (`ASVS-5.0:V6`) and Trust
  Services Criteria (`TSC:CC6.1`). No standard text is reproduced.
- **A mapping is not verification.** A reference says where a control is relevant,
  never that it was checked.
- **Manual or automated.** Each entry states which kind of check it needs.

Each entry has scope, evidence, frequency, owner role, limitations, reviewer action,
remediation and references. `catalog.Load()` validates the schema, unique IDs and
reference format.

## Adapter contract

Other packages evaluate controls by implementing:

```go
type Adapter interface { Evaluate(catalog.Control) catalog.Result }
```

`Catalog.Evaluate(adapter)` returns one `Result` per control. Status must be
`pass`, `fail` or `unknown`. An unsupported value or a pass without evidence
becomes unknown. The local adapter keeps failures ahead of unknowns and
unknowns ahead of passes. It displays up to 12 supporting signals per row.
The [v2 engine](control-v2.md) applies owners, freshness and exceptions.
Collection age measures time since inspection. A local observation expires
after 24 hours and a test sample after eight days from its earliest decision.
An exception preserves the underlying status and the recommended action.

## Controls

| ID | Domain | Title | Check | Frequency | Owner role | References |
|----|--------|-------|-------|-----------|------------|------------|
| IAM-01 | identity | Multi-factor sign-in for administrators | automated | weekly | Identity administrator | ASVS-5.0:V6, ASVS-5.0:V7, ASVS-5.0:V8, TSC:CC6.1, TSC:CC6.2, TSC:CC6.3 |
| IAM-02 | identity | Joiner and leaver access | manual | monthly | Identity administrator | ASVS-5.0:V6, ASVS-5.0:V7, ASVS-5.0:V8, TSC:CC6.1, TSC:CC6.2, TSC:CC6.3 |
| IAM-03 | identity | Quarterly access review | manual | quarterly | Identity administrator | ASVS-5.0:V6, ASVS-5.0:V7, ASVS-5.0:V8, TSC:CC6.1, TSC:CC6.2, TSC:CC6.3 |
| IAM-04 | identity | No shared administrator accounts | automated | weekly | Identity administrator | ASVS-5.0:V6, ASVS-5.0:V7, ASVS-5.0:V8, TSC:CC6.1, TSC:CC6.2, TSC:CC6.3 |
| IAM-05 | identity | Session expiry | automated | monthly | Identity administrator | ASVS-5.0:V6, ASVS-5.0:V7, ASVS-5.0:V8, TSC:CC6.1, TSC:CC6.2, TSC:CC6.3 |
| CHG-01 | change | Reviewed changes to protected branches | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-02 | change | Required checks before merge | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-03 | change | Production configuration as code | manual | quarterly | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-04 | change | Emergency change record | manual | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-05 | change | Release rollback plan | manual | per release | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-06 | change | Default review ownership | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-07 | change | Workflow permission defaults | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-08 | change | Recurring security testing | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-09 | change | Guide link targets | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| CHG-10 | change | Workflow scanner findings | automated | per change | Engineering lead | ASVS-5.0:V15, ASVS-5.0:V13, TSC:CC8.1 |
| DAT-01 | data | Sensitive data inventory | manual | quarterly | Data owner | ASVS-5.0:V14, ASVS-5.0:V11, ASVS-5.0:V12, TSC:C1.1, TSC:C1.2, TSC:CC6.7 |
| DAT-02 | data | Encryption in transit | automated | monthly | Data owner | ASVS-5.0:V14, ASVS-5.0:V11, ASVS-5.0:V12, TSC:C1.1, TSC:C1.2, TSC:CC6.7 |
| DAT-03 | data | Encryption at rest | automated | monthly | Data owner | ASVS-5.0:V14, ASVS-5.0:V11, ASVS-5.0:V12, TSC:C1.1, TSC:C1.2, TSC:CC6.7 |
| DAT-04 | data | Retention and disposal | manual | quarterly | Data owner | ASVS-5.0:V14, ASVS-5.0:V11, ASVS-5.0:V12, TSC:C1.1, TSC:C1.2, TSC:CC6.7 |
| DAT-05 | data | Secrets kept out of source | automated | per change | Data owner | ASVS-5.0:V14, ASVS-5.0:V11, ASVS-5.0:V12, TSC:C1.1, TSC:C1.2, TSC:CC6.7 |
| SUP-01 | supply | Locked dependency versions | automated | per change | Engineering lead | ASVS-5.0:V15, TSC:CC8.1, TSC:CC9.2 |
| SUP-02 | supply | Dependency update policy | automated | weekly | Engineering lead | ASVS-5.0:V15, TSC:CC8.1, TSC:CC9.2 |
| SUP-03 | supply | Build provenance | automated | per release | Engineering lead | ASVS-5.0:V15, TSC:CC8.1, TSC:CC9.2 |
| SUP-04 | supply | Pinned CI actions and images | automated | per change | Engineering lead | ASVS-5.0:V15, TSC:CC8.1, TSC:CC9.2 |
| SUP-05 | supply | Third-party component review | manual | per change | Engineering lead | ASVS-5.0:V15, TSC:CC8.1, TSC:CC9.2 |
| AVL-01 | availability | Backups taken on schedule | automated | daily | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| AVL-02 | availability | Restore test | manual | quarterly | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| AVL-03 | availability | Capacity monitoring | automated | weekly | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| AVL-04 | availability | Health checks and alerting | automated | weekly | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| AVL-05 | availability | Documented recovery objectives | manual | annually | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| AVL-06 | availability | Recovery rehearsal record | automated | per change | Service owner | ASVS-5.0:V16, TSC:A1.1, TSC:A1.2, TSC:A1.3 |
| INC-01 | incident | Incident response plan | manual | annually | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| INC-02 | incident | Security event logging | automated | monthly | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| INC-03 | incident | Log retention | automated | quarterly | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| INC-04 | incident | Incident exercise | manual | annually | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| INC-05 | incident | Post-incident review | manual | per incident | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| INC-06 | incident | Disclosure policy record | automated | per change | Incident commander | ASVS-5.0:V16, TSC:CC7.3, TSC:CC7.4, TSC:CC7.5 |
| AIG-01 | ai | AI system inventory | manual | quarterly | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-02 | ai | Data sent to model providers | manual | quarterly | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-03 | ai | Human review of consequential output | manual | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-04 | ai | Model and prompt change control | manual | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-05 | ai | AI output evaluation | manual | per release | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-06 | ai | Tool permission limits | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-07 | ai | MCP endpoint transport | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-08 | ai | Agent credential placement | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-09 | ai | Hook or gateway configuration | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-10 | ai | Interactive approval policy | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-11 | ai | Harness instruction files | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-12 | ai | Instruction reference targets | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-13 | ai | Codex sandbox boundary | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| AIG-14 | ai | Linked test decisions | automated | per change | AI system owner | ASVS-5.0:V2, ASVS-5.0:V14, TSC:CC3.2, TSC:PI1.1 |
| VEN-01 | vendor | Vendor inventory | manual | quarterly | Vendor manager | TSC:CC9.2 |
| VEN-02 | vendor | Vendor risk assessment | manual | per vendor | Vendor manager | TSC:CC9.2 |
| VEN-03 | vendor | Vendor assurance reports | manual | annually | Vendor manager | TSC:CC9.2 |
| VEN-04 | vendor | Contractual security terms | manual | per vendor | Vendor manager | TSC:CC9.2 |
| VEN-05 | vendor | Vendor offboarding | manual | per vendor | Vendor manager | TSC:CC9.2 |
