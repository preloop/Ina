package main

import (
	"slices"

	"ina.sh/ina/internal/governance"
)

type counts struct {
	Met       int `json:"met"`
	Exception int `json:"exception"`
	Unknown   int `json:"unknown"`
	Stale     int `json:"stale"`
}

type coverage struct {
	Denominator     int      `json:"denominator"`
	CurrentCovered  int      `json:"current_covered"`
	PreviousCovered *int     `json:"previous_covered,omitempty"`
	NewControls     []string `json:"new_controls"`
	RemovedControls []string `json:"removed_controls"`
}

type remediationDraft struct {
	Key                   string `json:"key"`
	ControlID             string `json:"control_id"`
	State                 string `json:"state"`
	Action                string `json:"action"`
	PreviouslyException   bool   `json:"previously_exception"`
	CurrentStatus         status `json:"current_status,omitempty"`
	ClosureReviewEligible bool   `json:"closure_review_eligible"`
}

type evidenceRequest struct {
	ControlID string `json:"control_id"`
	Reason    string `json:"reason"`
}

type regression struct {
	Kind      string `json:"kind"`
	ControlID string `json:"control_id,omitempty"`
	Previous  status `json:"previous_status,omitempty"`
	Current   status `json:"current_status,omitempty"`
}

type improvement struct {
	Action         string `json:"action"`
	Rationale      string `json:"rationale"`
	Test           string `json:"test"`
	ExpectedResult string `json:"expected_result"`
}

type report struct {
	Governance            *governance.Receipt `json:"governance_receipt,omitempty"`
	VerifiedHostedSamples *int                `json:"verified_hosted_samples,omitempty"`
	Service               string              `json:"service"`
	Week                  string              `json:"week"`
	ArtifactVerified      bool                `json:"artifact_verified"`
	Counts                counts              `json:"counts"`
	Coverage              coverage            `json:"coverage"`
	RemediationDrafts     []remediationDraft  `json:"remediation_drafts"`
	EvidenceRequests      []evidenceRequest   `json:"evidence_requests"`
	SuggestedImprovement  *improvement        `json:"suggested_improvement,omitempty"`
	Regressions           []regression        `json:"regressions"`
}

func review(current snapshot, previous *snapshot) report {
	result := report{
		Service:          current.service,
		Week:             current.week,
		ArtifactVerified: current.artifactVerified,
		Coverage: coverage{
			NewControls:     []string{},
			RemovedControls: []string{},
		},
		RemediationDrafts: []remediationDraft{},
		EvidenceRequests:  []evidenceRequest{},
		Regressions:       []regression{},
	}

	ids := make([]string, 0, len(current.controls))
	for id := range current.controls {
		ids = append(ids, id)
	}
	var priorControls map[string]status
	if previous != nil {
		priorControls = previous.controls
		previousCovered := 0
		result.Coverage.PreviousCovered = &previousCovered
		for id, before := range priorControls {
			if before == met || before == exception {
				previousCovered++
			}
			if _, present := current.controls[id]; !present {
				ids = append(ids, id)
			}
		}
		if previous.artifactVerified && !current.artifactVerified {
			result.Regressions = append(result.Regressions, regression{Kind: "artifact_verification_lost"})
		}
	}
	slices.Sort(ids)
	result.Coverage.Denominator = len(ids)

	for _, id := range ids {
		now, before := current.controls[id], priorControls[id]
		switch now {
		case met:
			result.Counts.Met++
		case exception:
			result.Counts.Exception++
		case unknown:
			result.Counts.Unknown++
			result.EvidenceRequests = append(result.EvidenceRequests, evidenceRequest{id, "missing"})
		case stale:
			result.Counts.Stale++
			result.EvidenceRequests = append(result.EvidenceRequests, evidenceRequest{id, "stale"})
		case "":
			result.Coverage.RemovedControls = append(result.Coverage.RemovedControls, id)
			result.EvidenceRequests = append(result.EvidenceRequests, evidenceRequest{id, "removed"})
		}
		if previous != nil && before == "" {
			result.Coverage.NewControls = append(result.Coverage.NewControls, id)
		}
		if now == exception || before == exception {
			draft := remediationDraft{
				Key:                 current.service + ":" + id,
				ControlID:           id,
				State:               "open",
				Action:              "Remediate the exception and submit fresh evidence for reassessment.",
				PreviouslyException: before == exception,
				CurrentStatus:       now,
			}
			if now != exception {
				draft.State = "pending_reassessment"
				draft.Action = "Obtain fresh evidence before requesting closure review."
				if now == met && current.artifactVerified && current.week > previous.week {
					draft.ClosureReviewEligible = true
					draft.Action = "Review the linked change and later revision evidence before closing the finding."
				}
			}
			result.RemediationDrafts = append(result.RemediationDrafts, draft)
		}
		if before == met && now != met {
			result.Regressions = append(result.Regressions, regression{"control_no_longer_met", id, before, now})
		} else if (before == unknown || before == stale) && now == exception {
			result.Regressions = append(result.Regressions, regression{"exception_detected", id, before, now})
		} else if before == exception && now != met && now != exception {
			result.Regressions = append(result.Regressions, regression{"control_coverage_lost", id, before, now})
		}
	}
	result.Coverage.CurrentCovered = result.Counts.Met + result.Counts.Exception
	result.SuggestedImprovement = suggest(result)
	return result
}

func suggest(result report) *improvement {
	switch {
	case !result.ArtifactVerified:
		return &improvement{
			Action:         "Verify artifact identity in the next engine run.",
			Rationale:      "The snapshot reports unverified artifact identity.",
			Test:           "Rerun the engine offline with verified matching tested and deployed artifact digests.",
			ExpectedResult: "artifact_verified is true in the next engine snapshot.",
		}
	case len(result.EvidenceRequests) > 0:
		return &improvement{
			Action:         "Refresh evidence for the first requested control.",
			Rationale:      "At least one control lacks current evidence.",
			Test:           "Supply fresh evidence for that control and rerun the engine and review offline.",
			ExpectedResult: "The control has a met or exception status and its evidence request is absent.",
		}
	case result.Counts.Exception > 0:
		return &improvement{
			Action:         "Reassess the first current exception after remediation.",
			Rationale:      "Current evidence identifies an exception.",
			Test:           "Run the engine and review with the next week's evidence and this snapshot as the previous input.",
			ExpectedResult: "If remediation succeeds, the control is met and its draft is eligible for human closure review.",
		}
	default:
		return nil
	}
}

func governanceSuggestion(r governance.Receipt) *improvement {
	if r.HostedCoverage {
		scope := "One hosted sample verified."
		if r.Source == "synthetic" {
			scope = "One hosted sample verified in a synthetic demonstration."
		}
		return &improvement{
			Action: "Collect another independent hosted sample.",
			Rationale: scope + " The decision was " + r.DecisionMode +
				". Deployment was observed " + r.DeploymentTiming +
				" the sample. Population coverage remains unknown.",
			Test:           "Repeat the scoped calls and compare receiver counts on the pinned revision.",
			ExpectedResult: "A new sample can be assessed separately from weekly controls.",
		}
	}
	if r.Snapshot == "hosted_sample" {
		return &improvement{
			Action:         "Request fresh hosted evidence for the reported gaps.",
			Rationale:      r.Reason,
			Test:           "Check each gap and replay the linked files against the current revision.",
			ExpectedResult: "One hosted sample verifies within the eight-day window.",
		}
	}
	if r.Status == "matched" {
		return &improvement{
			Action:         "Request a redacted operational sample.",
			Rationale:      "The current test matches the policy. Hosted behavior remains unverified by this sample.",
			Test:           "Review a redacted operational read and linked hold, approval and release offline against the deployed policy.",
			ExpectedResult: "Independent operational evidence establishes whether the hosted decisions match.",
		}
	}
	return &improvement{
		Action:         "Request fresh governance test evidence for the current revision.",
		Rationale:      r.Reason,
		Test:           "Rerun the scoped read and approval-gated write and review the sanitized records offline.",
		ExpectedResult: "The current test snapshot matches within the eight-day window.",
	}
}
