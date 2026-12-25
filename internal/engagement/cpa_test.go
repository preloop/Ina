package engagement

import (
	"os"
	"slices"
	"strings"
	"testing"

	"ina.sh/ina/internal/readiness"
)

func TestCPASamples(t *testing.T) {
	for _, sample := range []struct {
		path   string
		render func() (string, error)
	}{
		{"testdata/buyer.md", BuyerDemo},
		{"testdata/cpa-handoff.md", HandoffDemo},
	} {
		t.Run(sample.path, func(t *testing.T) {
			want, err := os.ReadFile(sample.path)
			if err != nil {
				t.Fatal(err)
			}
			got, err := sample.render()
			if err != nil || got != string(want) {
				t.Fatal("regenerate and review the sample against the mock worksheet")
			}
		})
	}
}

// Check the scope and questions that were written specifically for this example.
func TestCPAScopeMatchesReadinessDemo(t *testing.T) {
	in, err := readiness.Parse(readiness.Demo)
	if err != nil {
		t.Fatal(err)
	}
	const boundary = "Hosted tracking API, web console and the production database. " +
		"Excludes the marketing site and office IT"
	if in.Service.Boundary != boundary || in.Objective.Type != readiness.ReviewPeriod ||
		!slices.Equal(in.OptionalCategories, []string{"availability", "confidentiality"}) {
		t.Fatal("review the example scope against the worksheet")
	}
	var julyApproval bool
	for _, control := range in.Controls {
		if control.Category == "confidentiality" {
			t.Fatal("the samples describe missing confidentiality coverage")
		}
		if control.Area == "backups" && control.Design.Approved == "2026-07-03" {
			julyApproval = true
		}
	}
	if !julyApproval {
		t.Fatal("review the backup question against the worksheet")
	}
}

func TestBuyerSummaryWithholdsPrivateText(t *testing.T) {
	in, err := readiness.Parse(readiness.Demo)
	if err != nil {
		t.Fatal(err)
	}
	before := buyerSummary(in)
	const marker = "private worksheet detail"
	in.Organization, in.Service.Name, in.Service.Boundary = marker, marker, marker
	in.Systems[0].Name, in.Vendors[0].Name = marker, marker
	in.Controls[0].ID, in.Controls[0].Owner = marker, marker
	in.Controls[0].Description, in.Controls[0].Evidence[0].Reference = marker, marker
	in.Tasks[0].Title, in.Tasks[0].Owner = marker, marker
	if buyerSummary(in) != before {
		t.Fatal("private text changed the buyer draft")
	}

	// A deadline on the worksheet date is still open, not overdue.
	in.Tasks = []readiness.Task{
		{Due: in.Objective.AsOf}, {Due: "2026-04-04", Done: true}, {},
	}
	summary := buyerSummary(in)
	for _, want := range []string{
		"| Open tasks | 2 |", "| Open tasks past due | 0 |",
		"| Open tasks without a due date | 1 |",
	} {
		if !strings.Contains(summary, want) {
			t.Error("wrong task totals")
		}
	}
}
