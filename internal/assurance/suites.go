package assurance

import (
	"regexp"
	"slices"
	"strings"
)

type suiteTopic struct {
	Theme                      int
	Selector                   string
	Question, Exercises, Limit string
	FixtureCase                string
}

var suiteThemes = []string{
	"Account boundaries and permissions",
	"Approval and execution decisions",
	"Redaction and recording",
	"CI diagnostics",
	"Additional recorded checks",
}

func describeSuite(item step) suiteTopic {
	name, _, _ := strings.Cut(item.Name, " · ")
	topic, known := suiteTopics[strings.ToLower(strings.TrimSpace(name))]
	if known {
		args := strings.Fields(item.Command)
		if slices.Contains(args, "pytest") && slices.Contains(args, topic.Selector) {
			return topic
		}
	}
	return suiteTopic{Theme: len(suiteThemes) - 1}
}

var (
	pytestFixtureResult = regexp.MustCompile(`^\[[^\r\n]+\][ \t]+(PASSED|FAILED|SKIPPED)[ \t]+\[[ \t]*[0-9]{1,3}%\][ \t]*$`)
	escapedPEMStub      = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----\\n[A-Za-z _-]{1,16}\\n-----END [A-Z ]*PRIVATE KEY-----`)
)

func publicTranscript(item step) bool {
	if !privateText.MatchString(item.Output) {
		return true
	}

	// These two published suites put synthetic credential or URL examples in
	// pytest case IDs. Preserve those IDs in the signed transcript. Captured
	// output, failure bodies and other result lines still receive the full scan.
	suite := describeSuite(item)
	if suite.FixtureCase == "" {
		return false
	}
	prefix := suite.Selector + "::" + suite.FixtureCase
	var captured strings.Builder
	for line := range strings.SplitSeq(item.Output, "\n") {
		if caseID, ok := strings.CutPrefix(line, prefix); ok && pytestFixtureResult.MatchString(caseID) {
			// A short, escaped prose stub can appear in the redactor's case
			// label. Full PEM bodies and local paths are never exempt.
			if restrictedTranscript.MatchString(escapedPEMStub.ReplaceAllString(caseID, "")) {
				return false
			}
		} else {
			captured.WriteString(line)
		}
		captured.WriteByte('\n')
	}
	return !privateText.MatchString(captured.String())
}

var suiteTopics = map[string]suiteTopic{
	"account isolation": {
		Theme: 0, Selector: "tests/security/test_account_scoped_lookups.py",
		Question:  "Do selected lookups and writes stay within the account?",
		Exercises: "Account-scoped reads and writes for selected records, including cross-account denials and same-account access.",
		Limit:     "Coverage is specific to these records and entry points. Other APIs and deployment boundaries require separate evidence.",
	},
	"approval permissions": {
		Theme: 1, Selector: "tests/security/test_approval_bypass_permission_gate.py",
		Question:  "Who can change whether an approval is required?",
		Exercises: "Permission checks for listing and changing approval overrides, including the behavior with and without the authorization plugin.",
		Limit:     "Core cases include permissive behavior when no authorizer is installed. Confirm the effective authorizer and roles in the intended environment.",
	},
	"session write permissions": {
		Theme: 0, Selector: "tests/endpoints/test_session_write_permissions.py",
		Question:  "Which session writes are available to each role?",
		Exercises: "Personal and shared saved searches, sharing permissions with the plugin, and access to session submission and replay handlers.",
		Limit:     "Handler access alone leaves authorization inside the downstream execution service open.",
	},
	"mcp credential masking": {
		Theme: 2, Selector: "tests/endpoints/test_mcp_server_secret_redaction.py",
		Question:  "Do MCP configuration responses mask stored credentials?",
		Exercises: "Masking for server reads, policy snapshots and rollback diffs, plus update behavior when a masked credential is sent back.",
		Limit:     "Credential storage, rotation and other response or logging paths require separate evidence.",
	},
	"gateway text redaction": {
		Theme: 2, Selector: "tests/services/test_gateway_text_redaction.py",
		Question:    "Which credential formats does the gateway text scrubber recognize?",
		Exercises:   "Pattern-based masking and non-matching cases against synthetic strings, including checks for representative credential formats.",
		Limit:       "Pattern coverage depends on the fixture set. New formats and whether every output path invokes the scrubber require separate evidence.",
		FixtureCase: "test_redaction_rules",
	},
	"sensitive data redaction": {
		Theme: 2, Selector: "tests/services/test_sensitive_data_redaction.py",
		Question:  "Do configured redaction rules apply before selected data is stored?",
		Exercises: "Typed masking in text and structured values, account and rule scoping, cache changes, and writes for selected policy and flow records.",
		Limit:     "The evidence applies to configured rules and covered storage paths. Other data types, paths and deployed rules remain open.",
	},
	"ci health signatures": {
		Theme: 3, Selector: "tests/services/ci_health/test_ci_health_signatures.py",
		Question:  "Can CI failures be grouped consistently from recorded output?",
		Exercises: "Stable failure identifiers across representative pytest, Go, JavaScript and JUnit output, including parsing bounds and a fallback.",
		Limit:     "Parser behavior leaves required CI gates, real job reliability and release enforcement open.",
	},
	"external approvals": {
		Theme: 1, Selector: "tests/services/test_external_approval_boundaries.py",
		Question:    "What data and actions cross an external approval handoff?",
		Exercises:   "Handoff URL validation, bounded webhook input, redaction of selected result fields, and externally routed notifications.",
		Limit:       "Partner-side authorization, delivery and behavior with a live external provider require separate evidence.",
		FixtureCase: "test_unsafe_external_url_is_rejected",
	},
	"flow approval policy": {
		Theme: 1, Selector: "tests/services/test_flow_approval_policy.py",
		Question:  "When does a flow require human approval?",
		Exercises: "Default and explicit policy decisions, tool and workspace scope, and grants bound to the session, account and execution lifetime.",
		Limit:     "The configured policies and grants in a live installation need separate evidence.",
	},
	"gateway activity isolation": {
		Theme: 2, Selector: "tests/services/test_model_gateway_activity_isolation.py",
		Question:  "Can a recording failure interrupt a gateway request?",
		Exercises: "Failure isolation in activity recording, rollback and retry behavior, exception logging, and metadata sanitization before a database write.",
		Limit:     "These cases leave long-running availability, telemetry completeness and outages outside the exercised scenarios open.",
	},
	"execution controls": {
		Theme: 1, Selector: "tests/endpoints/test_control_permissions.py",
		Question:  "Do execution control actions check permission before side effects?",
		Exercises: "Selected desktop, agent and execution actions, including ordering before lookup or command delivery and preservation of reference scope.",
		Limit:     "Coverage depends on the selected routes and authorization setup. Other control surfaces and deployed permissions remain open.",
	},
}
