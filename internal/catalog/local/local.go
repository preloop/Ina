// Package local maps first-party evidence to the catalog. Its output is a
// separate view of local signals and never changes the signed pack or gates.
package local

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"ina.sh/ina/internal/agentcfg"
	"ina.sh/ina/internal/catalog"
	"ina.sh/ina/internal/control"
	v2 "ina.sh/ina/internal/controlv2"
	"ina.sh/ina/internal/governance"
	"ina.sh/ina/internal/review"
	"ina.sh/ina/internal/scanners"
)

type Policy struct {
	Owners     map[string]string `json:"owners"`
	Exceptions []v2.Exception    `json:"exceptions"`
}

type Input struct {
	Collected time.Time
	Revision  string
	Scan      []control.Result
	Review    []review.Finding
	Inventory *agentcfg.Inventory
	Scanners  []scanners.Result
	Sample    *governance.Receipt
	Policy    Policy
}

type Report struct {
	Version     string              `json:"version"`
	Collected   time.Time           `json:"collected"`
	Revision    string              `json:"revision"`
	Scope       []string            `json:"scope"`
	Limitations string              `json:"limitations"`
	Decided     int                 `json:"decided"`
	Applicable  int                 `json:"applicable"`
	Manual      int                 `json:"manual"`
	Unsupported int                 `json:"unsupported"`
	Inventory   *agentcfg.Inventory `json:"inventory,omitempty"`
	Results     []Row               `json:"results"`
}

type Row struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	Kind          string     `json:"kind"`
	Behavior      string     `json:"observed_behavior"`
	Applicability string     `json:"applicability"`
	Status        string     `json:"status"`
	Owner         string     `json:"owner"`
	Age           string     `json:"age"`
	Evidence      []string   `json:"evidence,omitempty"`
	Limit         string     `json:"limitation"`
	Action        string     `json:"action"`
	Outcome       v2.Outcome `json:"outcome"`
}

var scanIDs = map[string]string{
	"lock": "SUP-01", "ci": "CHG-02", "policy": "INC-06", "provenance": "SUP-03", "restore": "AVL-06",
}

var reviewIDs = map[string]string{
	"review-ownership": "CHG-06", "response-policy": "INC-06", "ci-tests": "CHG-02",
	"action-pinning": "SUP-04", "workflow-permissions": "CHG-07", "release-attestation": "SUP-03",
	"recovery-rehearsal": "AVL-06", "security-testing": "CHG-08", "guide-links": "CHG-09",
}

var toolIDs = map[string]string{"gitleaks": "DAT-05", "zizmor": "CHG-10", "scorecard": "CHG-01"}

var kinds = map[string]string{
	"CHG-01": "public scanner", "CHG-02": "CI records", "DAT-05": "local scanner",
	"SUP-01": "dependency records", "SUP-02": "update configuration", "SUP-03": "release records", "SUP-04": "workflow configuration",
	"CHG-06": "ownership configuration", "CHG-07": "workflow configuration", "CHG-08": "testing records",
	"CHG-09": "guide links", "CHG-10": "local scanner", "INC-06": "policy record", "AVL-06": "recovery record",
	"AIG-06": "configuration", "AIG-07": "configuration", "AIG-08": "configuration", "AIG-09": "configuration",
	"AIG-10": "configuration", "AIG-11": "configuration", "AIG-12": "configuration", "AIG-13": "configuration",
	"AIG-14": "supplied decisions",
}

var limits = map[string]string{
	"CHG-01": "Scorecard branch protection score for the named public target only. No individual review was checked.",
	"CHG-02": "Local CI declaration or test configuration only. Merge requirements were not queried.",
	"DAT-05": "gitleaks working tree result only. Git history and remote repositories are excluded.",
	"SUP-01": "Records or adjacent locks only. Fixed-path scan covers root, cli/, backend/ and frontend/. Other scan paths excluded.",
	"SUP-02": "Update declarations only. Bot activity and triage were not checked.",
	"SUP-03": "Provenance record or workflow signal only. Signatures and deployments were not verified.",
	"SUP-04": "External GitHub action pins only. Container images and publisher identity were not checked.",
	"CHG-10": "Offline zizmor findings for direct workflow files only. No online checks.",
	"AIG-09": "A declared hook or base URL cannot establish routing, enforcement or logging.",
}

type signal struct{ status, detail string }
type adapter map[string][]signal

func (a adapter) add(id, status, detail string) {
	if id != "" {
		a[id] = append(a[id], signal{status, detail})
	}
}

func (a adapter) Evaluate(c catalog.Control) catalog.Result {
	r := catalog.Result{Status: "unknown"}
	if c.Check == catalog.Manual || len(a[c.ID]) == 0 {
		return r
	}
	r.Status = "pass"
	for _, s := range a[c.ID] {
		if s.status == "fail" {
			r.Status = "fail"
		} else if s.status != "pass" && r.Status != "fail" {
			r.Status = "unknown"
		}
		if s.detail != "" && len(r.Evidence) < 12 {
			r.Evidence = append(r.Evidence, s.status+" / "+s.detail)
		}
	}
	if len(a[c.ID]) > 12 {
		r.Evidence = append(r.Evidence, "Additional signals included in status")
	}
	return r
}

func (in Input) collect(r *Report) adapter {
	a := adapter{}
	if in.Scan != nil {
		r.Scope = append(r.Scope, "Five fixed-path scan rules. Other paths excluded.")
		for _, id := range scanIDs {
			a[id] = []signal{}
		}
		if len(in.Scan) == 0 {
			r.Scope = append(r.Scope, "No usable scan pack or checkout. Fixed-path evidence unavailable.")
		}
		for _, s := range in.Scan {
			if s.Status == "pass" && len(s.Evidence) == 0 {
				s.Status = "unknown"
			}
			evidence := "scan " + s.ID + " / " + s.Reason
			if s.Status == "excluded" && s.ID == "lock" {
				evidence += " / excluded lock paths in root, cli/, backend/ and frontend/"
			}
			a.add(scanIDs[s.ID], s.Status, evidence)
		}
	}
	if in.Review != nil {
		r.Scope = append(r.Scope, "Local review excludes nested repositories and common test, dependency and build trees.")
		for _, s := range in.Review {
			id := reviewIDs[s.ID]
			switch {
			case strings.HasSuffix(s.ID, "-locks"):
				id = "SUP-01"
			case strings.HasSuffix(s.ID, "-updates"):
				id = "SUP-02"
			case s.ID == "dependency-coverage":
				a.add("SUP-02", "unknown", s.ID+" / "+s.Evidence)
				id = "SUP-01"
			}
			status := s.Status
			if status == "gap" {
				status = "fail"
			}
			a.add(id, status, s.ID+" / "+s.Evidence)
		}
	}
	if inv := in.Inventory; inv != nil {
		r.Scope = append(r.Scope, "Configuration only / "+strings.Join(inv.Scopes, ", ")+". Links and nested repositories excluded.")
		for id, k := range kinds {
			if k == "configuration" {
				a[id] = []signal{}
			}
		}
		for _, s := range inv.Signals() {
			a.add(s.ID, s.Status, s.Detail)
		}
	}
	for _, s := range in.Scanners {
		r.Scope = append(r.Scope, "Optional scanner / "+s.Tool)
		a.add(toolIDs[s.Tool], s.Status, s.Tool+" / "+s.Detail)
	}
	if s := in.Sample; s != nil {
		r.Scope = append(r.Scope, "Separate "+s.Source+" decision sample. No behavior inferred from settings.")
		status, detail := "unknown", s.Reason
		if s.Status == "matched" && s.SourceSHA == in.Revision {
			status, detail = "pass", "Linked assigned read and approved write"
		}
		a.add("AIG-14", status, s.Source+" / "+detail)
	}
	return a
}

var alias = regexp.MustCompile(`^(?:team|role)-[1-9][0-9]{0,5}$`)

func engineID(id string) string {
	return "catalog." + strings.ToLower(strings.ReplaceAll(id, "-", "")) + "@v1"
}

func (p Policy) validate(c catalog.Catalog) error {
	for id, owner := range p.Owners {
		if _, ok := c.Get(id); !ok || !alias.MatchString(owner) {
			return fmt.Errorf("invalid owner or control")
		}
	}
	for _, e := range p.Exceptions {
		if kinds[e.ControlID] == "" || !alias.MatchString(e.Approver) || !slices.Contains([]string{"temporary", "migration", "compensating-control"}, e.Reason) {
			return fmt.Errorf("invalid exception")
		}
	}
	return nil
}

// Evaluate builds one outcome per catalog control. The engine retains the
// underlying status even when a time-bounded exception accepts risk.
func Evaluate(in Input, now time.Time) (Report, error) {
	c, err := catalog.Load()
	if err != nil {
		return Report{}, err
	}
	if err := in.Policy.validate(c); err != nil {
		return Report{}, err
	}
	if in.Revision == "" {
		in.Revision = "unknown"
	}
	r := Report{Version: c.Version, Collected: in.Collected, Revision: in.Revision, Inventory: in.Inventory,
		Limitations: "First-party evidence. Status covers the named signal only. No independent review, live agent activity or production behavior was verified."}
	a := in.collect(&r)
	engine := v2.Input{Platform: "local"}
	for _, ex := range in.Policy.Exceptions {
		if _, selected := a[ex.ControlID]; !selected {
			return Report{}, fmt.Errorf("exception outside selected scope")
		}
		ex.ControlID = engineID(ex.ControlID)
		engine.Exceptions = append(engine.Exceptions, ex)
	}
	for i, result := range c.Evaluate(a) {
		x := c.Controls[i]
		row := Row{ID: x.ID, Title: x.Title, Owner: x.OwnerRole, Status: "unknown", Evidence: result.Evidence, Kind: kinds[x.ID],
			Behavior: "unobserved", Age: "unknown", Limit: x.Limitations, Action: x.Remediation, Applicability: "in scope"}
		if v := limits[x.ID]; v != "" {
			row.Limit = v
		}
		if owner := in.Policy.Owners[x.ID]; owner != "" {
			row.Owner = owner
		}
		check := v2.Control{ID: engineID(x.ID), Title: x.Title, Owner: row.Owner, Remediation: x.Remediation, MaxAge: 24 * time.Hour}
		values, selected := a[x.ID]
		switch {
		case x.Check == catalog.Manual:
			row.Applicability, row.Kind = "manual", "manual"
			row.Action = x.ReviewerAction
			r.Manual++
		case row.Kind == "":
			row.Applicability, row.Kind = "no local adapter", "external"
			r.Unsupported++
		case !selected:
			row.Applicability = "outside selected scope"
		case len(values) == 1 && values[0].status == "excluded":
			row.Applicability = "excluded"
			check.AppliesTo = []string{"excluded"}
		default:
			r.Applicable++
			if len(values) > 0 {
				obs := v2.Observation{ControlID: check.ID, Result: v2.Result(result.Status), ObservedAt: in.Collected, Source: v2.Source{Provider: row.Kind, Revision: in.Revision}}
				if x.ID == "AIG-14" && in.Sample != nil {
					check.MaxAge = 8 * 24 * time.Hour
					row.Behavior = in.Sample.Source + " sample / " + in.Sample.Status
					when, _ := time.Parse(time.RFC3339Nano, in.Sample.ObservedFrom)
					if !when.IsZero() && !when.After(now) {
						obs.ObservedAt = when
					} else {
						obs.Result = v2.ResultUnknown
					}
				}
				row.Age = now.Sub(obs.ObservedAt).Truncate(time.Second).String()
				engine.Observations = append(engine.Observations, obs)
			}
		}
		engine.Controls = append(engine.Controls, check)
		r.Results = append(r.Results, row)
	}
	outcomes, err := v2.Evaluate(engine, now)
	if err != nil {
		return Report{}, err
	}
	byID := map[string]v2.Outcome{}
	for _, o := range outcomes {
		byID[o.ControlID] = o
	}
	for i := range r.Results {
		row := &r.Results[i]
		row.Outcome = byID[engineID(row.ID)]
		if row.Outcome.Reason == "observation stale" {
			row.Evidence = []string{"Expired observation. Collect fresh evidence."}
		}
		switch row.Outcome.Underlying {
		case v2.Verified:
			row.Status = "pass"
			r.Decided++
		case v2.Failed:
			row.Status = "fail"
			r.Decided++
		case v2.NotApplicable:
			row.Status = "excluded"
		}
	}
	return r, nil
}
