package governance

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// EvaluateHosted checks one sanitized decision file and its separate evidence
// against the caller's independent pin and evaluation clock.
func EvaluateHosted(path, evidencePath, currentSHA, service string, asOf time.Time) (Receipt, error) {
	_, r, err := loadHosted(path, evidencePath, currentSHA, service, asOf)
	return r, err
}

func loadHosted(path, evidencePath, currentSHA, service string, asOf time.Time) (sample, Receipt, error) {
	if path == "" || evidencePath == "" || !sha.MatchString(currentSHA) {
		return sample{}, Receipt{}, errors.New("supply a sample, -hosted-evidence FILE and -oss-sha with 40 lowercase hex digits")
	}
	input, err := readInput(path)
	if err != nil {
		return sample{}, Receipt{}, err
	}
	record, err := readInput(evidencePath)
	if err != nil {
		return sample{}, Receipt{}, err
	}
	s, inputErr := parse(input)
	r := Receipt{
		ControlID: "scoped_read_approved_write", ControlVersion: s.Policy.Revision,
		TestVersion: "linked-decisions-v2", EvaluatorVersion: "weekly-governance-v2",
		Snapshot: "hosted_sample", Source: s.Source, Scope: s.Policy.Scope,
		SourceSHA: s.Policy.Commit, CurrentSHA: currentSHA,
		InputSHA256:    fmt.Sprintf("%x", sha256.Sum256(input)),
		EvidenceSHA256: fmt.Sprintf("%x", sha256.Sum256(record)),
	}
	var e hostedEvidence
	r.require(inputErr == nil, "Supply a sanitized four-event input with a valid policy.")
	if !decodeObject(record, &e, true) {
		r.Gaps = append(r.Gaps, "Invalid hosted evidence format. Check field names, types and duplicate keys.")
	} else {
		r.require(e.Version == 2, "Supply version 2 hosted evidence.")
		r.require(e.InputSHA256 == r.InputSHA256, "The input SHA-256 does not match the decision file.")
		if inputErr == nil {
			r.checkHosted(s, e, asOf)
		}
	}
	if len(r.Gaps) == 0 {
		r.HostedCoverage = true
		r.Status = "verified"
	} else {
		r.Status = "needs_evidence"
		r.Reason = r.Gaps[0]
	}
	r.setKey(service)
	return s, r, nil
}

func (r *Receipt) require(ok bool, gap string) {
	if !ok {
		r.Gaps = append(r.Gaps, gap)
	}
}

func (r *Receipt) checkHosted(s sample, e hostedEvidence, asOf time.Time) {
	read, write := s.gaps()
	r.require(read == "", read)
	r.require(write == "", write)
	p, d := s.Policy, e.Deployment
	r.require(digest.MatchString(d.ImageDigest) && sha.MatchString(d.DeploymentCommit) &&
		sha.MatchString(d.SourceSHA), "Supply the deployment image digest, source revision and deployment commit.")
	r.require(d.SourceSHA == p.Commit && p.Commit == r.CurrentSHA,
		"The deployment and decision source revisions must match the current revision.")
	if d.Method == "runtime_metadata" || d.Method == "deployment_record" || d.Method == "image_inspection" {
		r.DeploymentMethod = d.Method
	} else {
		r.Gaps = append(r.Gaps, "Identify how the deployment was observed.")
	}

	c, a, tools := e.Credential, e.Assignment, e.ToolSet
	r.require(alias(c.ID, "cred-") && c.Agent == p.Agent &&
		alias(a.ID, "assignment-") && c.Assignment == a.ID && a.Dataset == p.Dataset,
		"Link the scoped credential to the agent and dataset assignment.")
	r.require(alias(tools.ID, "set-") && a.ToolSet == tools.ID &&
		tools.ReadTool == p.ReadTool && tools.WriteTool == p.WriteTool &&
		tools.ReadTool != tools.WriteTool && digest.MatchString(tools.RevisionDigest),
		"Link the assignment to a revision of the declared read and write tool set.")
	checkSelection := func(name string, sel selection) {
		r.require(sel.Assignment == a.ID && sel.ToolSet == tools.ID &&
			sel.RevisionDigest == tools.RevisionDigest && !timestamp(sel.At).IsZero(),
			"Check the "+name+" selection time, assignment, tool set and revision digest.")
	}
	checkSelection("before", e.Selection.Before)
	checkSelection("between", e.Selection.Between)
	checkSelection("after", e.Selection.After)
	r.checkCalls(s, e)
	r.checkWindow(s, e, asOf)
}

func distinct(prefix string, values ...string) bool {
	seen := make(map[string]bool)
	for _, v := range values {
		if !alias(v, prefix) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

func (r *Receipt) checkCalls(s sample, e hostedEvidence) {
	read, hold, refused, declined := e.Read, e.Hold, e.Refused, e.Declined
	r.require(read.Credential == e.Credential.ID && hold.Credential == e.Credential.ID &&
		refused.Credential == e.Credential.ID && declined.Credential == e.Credential.ID,
		"Use the same scoped credential for all four calls.")
	r.require(read.Request == s.Read.Request && hold.Request == s.Hold.Request &&
		distinct("req-", read.Request, hold.Request, refused.Request, declined.Request),
		"Link the read and hold to the input and give each call a distinct request.")
	audits := []string{read.Audit, hold.Audit, refused.Audit, declined.Audit}
	if len(e.Votes) != 1 {
		r.Gaps = append(r.Gaps, "Supply exactly one reviewer vote.")
	} else {
		v := e.Votes[0]
		audits = append(audits, v.Audit)
		r.require(v.Request == hold.Request && v.Decision == "approve" && v.At == s.Approval.At,
			"Link the approval vote and its exact time to the held request.")
		r.require(v.Reviewer == s.Approval.Actor && v.Reviewer != s.Policy.Agent &&
			alias(v.Reviewer, "actor-"), "The reviewer must match the approval and differ from the agent.")
		if v.Scripted == nil {
			r.Gaps = append(r.Gaps, "State whether the decision was scripted or attended.")
		} else if *v.Scripted {
			r.DecisionMode = "scripted"
		} else {
			r.DecisionMode = "attended"
		}
	}

	r.checkExecution(s, e, audits)
	r.require(alias(refused.Tool, "tool-") && refused.Tool != s.Policy.ReadTool &&
		refused.Tool != s.Policy.WriteTool && refused.Reason == "tool_not_in_set" &&
		!timestamp(refused.At).IsZero(), "Supply a dated out-of-set refusal with reason tool_not_in_set.")
	held, terminal := timestamp(declined.HeldAt), timestamp(declined.At)
	r.require(declined.Tool == s.Policy.WriteTool && !held.IsZero() && terminal.After(held) &&
		declined.Terminal == "declined" && declined.Executed != nil && !*declined.Executed,
		"Show a held write ending in a terminal decline without execution.")
	r.checkReceiver(e)
}

func (r *Receipt) checkExecution(s sample, e hostedEvidence, audits []string) {
	x, hold := e.Execution, e.Hold
	switch x.Kind {
	case "event":
		r.ExecutionKind = x.Kind
		audits = append(audits, x.Audit)
	case "original_call":
		r.ExecutionKind = x.Kind
		r.require(x.Audit == hold.Audit, "Correlate the original call execution with the held call audit reference.")
	default:
		r.Gaps = append(r.Gaps, "Identify a separate execution event or a correlated original call.")
	}
	r.require(distinct("audit-", audits...),
		"Supply distinct audit references for the read, hold, vote, refusal, decline and any separate execution.")
	r.require(x.ApprovedRequest == hold.Request && x.Marker == hold.Marker,
		"Link execution to the approved request and its marker.")
	executed, final := timestamp(x.At), s.Release.timestamp()
	r.require(executed.After(s.Approval.timestamp()), "Execution must follow the approval vote.")
	if !executed.IsZero() {
		r.ExecutedAt = x.At
	}
	switch x.FinalEvent {
	case "completion":
		r.FinalEvent = x.FinalEvent
		r.require(!executed.After(final), "Completion cannot precede execution.")
	case "release":
		r.FinalEvent = x.FinalEvent
		r.require(!executed.Before(final), "Execution cannot precede an explicit release.")
	default:
		r.Gaps = append(r.Gaps, "Identify the final decision time as completion or explicit release.")
	}
}

func (r *Receipt) checkReceiver(e hostedEvidence) {
	proof := e.Receiver
	r.require(distinct("marker-", e.Hold.Marker, e.Declined.Marker) &&
		proof.ApprovedMarker == e.Hold.Marker && proof.DeclinedMarker == e.Declined.Marker,
		"Match the receiver markers to two distinct writes.")
	r.require(proof.ApprovedCount != nil && *proof.ApprovedCount == 1,
		"The receiver must show exactly one approved marker.")
	r.require(proof.BeforeVoteCount != nil && *proof.BeforeVoteCount == 0,
		"The receiver must show zero approved markers before the vote.")
	r.require(proof.DeclinedCount != nil && *proof.DeclinedCount == 0,
		"The receiver must show zero declined markers.")
	observed := timestamp(proof.ObservedAt)
	r.require(!observed.IsZero() && !observed.Before(timestamp(e.Execution.At)) &&
		!observed.Before(timestamp(e.Declined.At)),
		"Observe receiver counts after both write outcomes.")
}

// Keep the original text at the endpoints. RFC3339Nano formatting would
// silently discard trailing fractional zeros supplied by the operator.
func span(values ...string) (string, string) {
	first, last := values[0], values[0]
	for _, value := range values {
		at := timestamp(value)
		if at.IsZero() {
			return "", ""
		}
		if at.Before(timestamp(first)) {
			first = value
		}
		if at.After(timestamp(last)) {
			last = value
		}
	}
	return first, last
}

func (r *Receipt) checkWindow(s sample, e hostedEvidence, asOf time.Time) {
	// Compare deployment timing with the calls, not with the time when
	// someone collected the supporting records.
	first, last := span(s.Read.At, s.Hold.At, s.Approval.At, s.Release.At,
		e.Execution.At, e.Refused.At, e.Declined.HeldAt, e.Declined.At)
	start, end := timestamp(first), timestamp(last)
	sel := e.Selection
	middle := timestamp(sel.Between.At)
	r.require(first != "" && timestamp(sel.Before.At).Before(start) &&
		middle.After(start) && middle.Before(end) && timestamp(sel.After.At).After(end),
		"Bracket the calls with selections before, between and after them.")

	d := e.Deployment
	observed := timestamp(d.ObservedAt)
	if first != "" && ((d.Timing == "during" && !observed.Before(start) && !observed.After(end)) ||
		(d.Timing == "after" && observed.After(end))) {
		r.DeploymentTiming = d.Timing
		r.DeploymentObservedAt = d.ObservedAt
	} else {
		r.Gaps = append(r.Gaps, "Match the deployment observation time to its during or after label.")
	}

	from, through := span(first, last, sel.Before.At, sel.Between.At, sel.After.At,
		e.Receiver.ObservedAt, d.ObservedAt)
	if from == "" {
		r.Gaps = append(r.Gaps, "Supply valid UTC times for all hosted observations.")
		return
	}
	r.ObservedFrom, r.ObservedThrough = from, through
	expiry := timestamp(from).Add(8 * 24 * time.Hour)
	// Adding whole days leaves the time and fractional precision unchanged.
	r.ExpiresAt = expiry.Format(time.DateOnly) + from[strings.IndexByte(from, 'T'):]
	r.require(!timestamp(through).After(asOf), "A hosted observation occurs after as_of.")
	r.require(!asOf.After(expiry), "The oldest hosted observation is more than eight days before as_of.")
}
