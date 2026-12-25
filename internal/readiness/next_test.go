package readiness

import (
	"strings"
	"testing"
)

func TestNext(t *testing.T) {
	in, err := Parse(Demo)
	if err != nil {
		t.Fatal(err)
	}
	got := Next(in)
	if got != Next(in) {
		t.Fatal("plan changed")
	}
	for _, want := range []string{"First-party", "independent CPA", "Type I", "specific date", "design", "Type II", "operated throughout", "Review applicability for 50", "Link DAT-04", "Clarify subservice", "due 2026-02-28 (overdue) · Identity lead", "due date missing", "missing window", "design is not documented", "Confirm the interview", "Locate dated operating records"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{"Enable quarterly access review reminders", "Private package lookup", "pass", "certified", "compliant"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %s", unwanted)
		}
	}
}

func TestNextWithNoExistingProgram(t *testing.T) {
	in, err := Parse([]byte(`{"version":1,"service":{"name":"Sample"},"objective":{"type":"point_in_time","as_of":"2026-01-31"}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := Next(in)
	for _, want := range []string{"covers a date only", "Service owner (proposed)", "due 2026-01-31", "Complete the system description", "Review applicability for 56", "No systems", "No control"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(got, "missed review") {
		t.Fatal("expected recurring operation at a date")
	}
}
