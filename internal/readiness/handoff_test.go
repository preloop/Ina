package readiness

import (
	"strings"
	"testing"
)

func TestHistoryAndAllowlist(t *testing.T) {
	for _, edit := range []func(*Input){
		func(in *Input) { in.Changes[0].Kind = "invalid" },
		func(in *Input) { in.Changes[0].ControlID = "invalid" },
		func(in *Input) { in.Exceptions[0].Expires = in.Exceptions[0].Granted },
		func(in *Input) { in.Exceptions[0].Expires = "2026-08-01" },
		func(in *Input) { in.Exceptions[0].Approver = "" },
		func(in *Input) { in.Scope.Excluded = []string{"invalid"} },
		func(in *Input) { in.Scope.Delivery = "invalid" },
		func(in *Input) { in.Scope.DataClasses = []string{"invalid"} },
		func(in *Input) { in.Changes[0].Detail = "pass" + "word: synthetic-marker" },
	} {
		if _, err := Handoff(demo(t, edit)); err == nil || strings.Contains(err.Error(), "synthetic-marker") {
			t.Fatal("invalid field accepted or repeated")
		}
	}
	input := demo(t, func(in *Input) {
		in.Exceptions[0].Granted = "2026-07-14"
		in.Exceptions[0].Expires = in.Objective.AsOf
		in.Exceptions[0].Reason = "synthetic-marker"
		in.Scope.Responsibilities[0].Detail = "synthetic-marker"
		in.Reviews[0].Windows[0].Samples[0] = "synthetic-marker"
		in.Controls[2].Evidence[0].Reference = "synthetic-marker"
		in.Changes[0].Reference = "synthetic-marker"
	})
	for name, file := range mustHandoff(t, input) {
		if strings.Contains(file, "synthetic-marker") {
			t.Error("redaction", name)
		}
		switch name {
		case "exceptions.md":
			if !strings.Contains(file, "expired") {
				t.Error("expiry boundary")
			}
		case "change-history.md", "populations.md", "evidence-index.md":
			if !strings.Contains(file, "Ref-006") {
				t.Error("inconsistent aliases", name)
			}
		}
	}
	if got := render(t, input); !strings.Contains(got, "Ref-006 — synthetic-marker") || !strings.Contains(got, "Exception EX-01 expired") {
		t.Error("missing local lookup or exception")
	}
}

func mustHandoff(t *testing.T, input []byte) map[string]string {
	t.Helper()
	docs, err := Handoff(input)
	if err != nil {
		t.Fatal(err)
	}
	return docs
}
