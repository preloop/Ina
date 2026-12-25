package review

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ownerLine   = regexp.MustCompile(`(?m)^\s*\*\s+(?:@[\w.-]+(?:/[\w.-]+)?|[\w.+-]+@[\w.-]+\.\w+)(?:\s|$)`)
	channel     = regexp.MustCompile(`[\w.+-]+@[\w.-]+\.\w+|private (?:vulnerability )?reporting|security/advisories/new|https://\S+/security\b`)
	deadline    = regexp.MustCompile(`(?:acknowledg\w*|respond|response|reply)[^.\n]{0,60}\b(?:\d+|one|two|three|five|seven) (?:business |working )?(?:hours?|days?|weeks?)\b`)
	datePattern = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
)

func contains(s string, terms ...string) bool {
	for _, t := range terms {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

func recent(s string, now time.Time) bool {
	today := now.Truncate(24 * time.Hour)
	for _, date := range datePattern.FindAllString(s, -1) {
		t, err := time.Parse(time.DateOnly, date)
		if err == nil && !t.After(today) && !t.Before(today.AddDate(-1, 0, 0)) {
			return true
		}
	}
	return false
}

func observed(ok bool) string {
	if ok {
		return "observed"
	}
	return "not observed"
}

func (p *project) assess(r *Record, now time.Time) {
	var owners, policy, restore, security, attested bool
	var missing []string
	var docs int
	for file, body := range p.files {
		switch category(file) {
		case "owners":
			owners = owners || ownerLine.MatchString(body)
		case "policy", "docs":
			docs++
			s := strings.ToLower(body)
			if category(file) == "policy" {
				checks := []struct {
					label string
					ok    bool
				}{
					{"report channel", channel.MatchString(s) &&
						contains(s, "report", "disclos")},
					{"response target", deadline.MatchString(s)},
					{"supported versions", contains(s, "supported version", "supported release", "support window", "versions supported", "latest version")},
				}
				var gaps []string
				for _, c := range checks {
					if !c.ok {
						gaps = append(gaps, c.label)
					}
				}
				if !policy || len(gaps) < len(missing) || (len(gaps) == len(missing) && strings.Join(gaps, ",") < strings.Join(missing, ",")) {
					missing = gaps
				}
				policy = true
			}
			for s := range strings.SplitSeq(s, "\n\n") {
				if len(s) > 2048 {
					continue
				}
				dated := recent(s, now) &&
					!contains(s, "not verified", "not successful", "unsuccessful", "failed")
				restore = restore || dated &&
					contains(s, "restore", "recovery", "rollback") &&
					contains(s, "rehears", "drill", "exercise", "restore test", "tested restore") &&
					contains(s, "passed", "successful", "verified", "rto met", "succeeded")
				security = security || contains(s, "security test", "security scan", "dependency audit", "security review", "security checks", "static analysis") &&
					contains(s, "weekly", "monthly", "quarterly", "every pull request", "each pull request", "each release", "every release", "in ci") &&
					contains(s, "triage", "owner", "remediat", "block the merge", "blocks merge")
				attested = attested || dated &&
					contains(s, "attestation", "slsa", "provenance") &&
					contains(s, "release", "artifact") &&
					contains(s, "verified", "verification passed") &&
					contains(s, "digest", "sha256", "signature")
			}
		}
	}
	p.add(r, "owners", "review-ownership", owners, true,
		fmt.Sprintf(
			"Catch-all CODEOWNERS rule with a team, user or email %s. "+
				"Review enforcement was not checked.", observed(owners)),
		"Assign a default reviewer with a * rule in CODEOWNERS and "+
			"require owner approval to prevent unreviewed changes.")
	evidence := "No standard disclosure policy found."
	if policy {
		evidence = "Disclosure policy includes a reporting route, response target and support scope. Contact delivery was not tested."
		if len(missing) > 0 {
			evidence = "Disclosure policy lacks clear signals for " + strings.Join(missing, ", ") + "."
		}
	}
	p.add(r, "policy", "response-policy", policy && len(missing) == 0, true,
		evidence,
		"Publish a private reporting channel, supported versions and "+
			"acknowledgment deadline so reports reach responders "+
			"promptly.")
	w := p.workflows(r)
	p.dependencies(r)
	p.guideLinks(r)
	p.missing["release"] = p.missing["ci"] || p.missing["docs"] || p.missing["policy"]
	p.add(r, "release", "release-attestation", attested || w.attest, true,
		fmt.Sprintf(
			"Versioned release attestation step %s. Verification record "+
				"from the past year %s. No signatures were checked.", observed(w.attest), observed(attested)),
		"Bind release artifacts to their build with provenance "+
			"attestations. Verify the digest and signer and record the "+
			"date and result.")
	p.missing["docs"] = p.missing["docs"] || p.missing["policy"]
	p.add(r, "docs", "recovery-rehearsal", restore, true,
		fmt.Sprintf(
			"Dated evidence of a successful recovery drill in the past "+
				"year %s across %d documents. No restore was run.", observed(restore), docs),
		"Rehearse restoring a backup to limit downtime. Record the "+
			"date, measured recovery time and validation result in a "+
			"recovery runbook.")
	p.missing["testing"] = p.missing["docs"] || p.missing["ci"]
	p.add(r, "testing", "security-testing", security || w.security, true,
		fmt.Sprintf(
			"Recurring security testing with follow-up language %s. CI "+
				"security check %s. Results were not inspected.", observed(security), observed(w.security)),
		"Schedule a dependency or static analysis check and assign a "+
			"triage owner so regressions receive follow-up.")
	sort.SliceStable(r.Findings, func(i, j int) bool { return rank(r.Findings[i].Status) < rank(r.Findings[j].Status) })
}

func rank(status string) int {
	switch status {
	case "gap":
		return 0
	case "unknown":
		return 1
	}
	return 2
}
