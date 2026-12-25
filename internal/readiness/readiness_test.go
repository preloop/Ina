package readiness

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func demo(t *testing.T, edit func(*Input)) []byte {
	t.Helper()
	var in Input
	if err := json.Unmarshal(Demo, &in); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(&in)
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func render(t *testing.T, data []byte) string {
	t.Helper()
	in, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return Render(in)
}

func TestDemoReportMatchesFixtureAndIsDeterministic(t *testing.T) {
	want, err := os.ReadFile("../../testdata/readiness/demo-report.md")
	if err != nil {
		t.Fatal(err)
	}
	got := render(t, Demo)
	if got != string(want) {
		t.Fatalf("demo report differs from testdata/readiness/demo-report.md:\n%s", got)
	}
	for range 20 {
		if render(t, Demo) != got {
			t.Fatal("report changed between runs")
		}
	}
}

func TestDemoReportIdentifiesGaps(t *testing.T) {
	got := render(t, Demo)
	for _, want := range []string{
		"### Missing owners (4)",
		"- System Production database has no owner.",
		"- Control CH-1: the design is documented but there is no dated operating evidence inside the review period.",
		"- Control IN-1: operating evidence is recorded but the design is not documented.",
		"- Control AR-1: evidence dated 2025-12-18 is outside the review period.",
		"- Control BK-1: evidence dated 2026-07-08 is outside the review period.",
		"- Control BK-1: design approval dated 2026-07-03 is after the review period ended.",
		"- Vendor Example Mailer: review dated 2025-09-02 is outside the review period.",
		"- Task Assign an owner for the production database: due 2026-06-15, 30 days overdue as of 2026-07-15.",
		"### Overdue tasks (2)",
		"Status: done",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, area := range []string{"Access reviews", "Changes", "Incidents", "Backups", "Vendor reviews"} {
		if !strings.Contains(got, "### "+area+"\n\n- ") {
			t.Errorf("demo has no control under %s", area)
		}
	}
}

func TestPointInTimeNeedsDesignNotOperatingEvidence(t *testing.T) {
	got := render(t, demo(t, func(in *Input) {
		in.Objective = Objective{Type: PointInTime, AsOf: "2026-07-05"}
	}))
	for _, want := range []string{
		"- Objective: point in time, as of 2026-07-05.",
		"- Control BK-1: evidence dated 2026-07-08 is dated after the as-of date.",
		"- Control IN-1: operating evidence is recorded but the design is not documented.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, not := range []string{"Control CH-1:", "outside the review period", "2025-12-18 is"} {
		if strings.Contains(got, not) {
			t.Errorf("point-in-time report contains %q", not)
		}
	}
}

func TestStarterIsValidAndListsEveryArea(t *testing.T) {
	got := render(t, Starter)
	for _, want := range []string{"The service boundary is not described.", "### Missing owners (8)", "### Vendor reviews\n\n- VR-1"} {
		if !strings.Contains(got, want) {
			t.Errorf("starter report lacks %q", want)
		}
	}
	if strings.Contains(got, "No control recorded.") {
		t.Error("starter leaves an area without a control")
	}
}

func TestReportMakesNoClaim(t *testing.T) {
	for _, data := range [][]byte{Demo, Starter} {
		got := strings.ToLower(render(t, data))
		for _, word := range []string{"pass", "compliant", "certif", "ready", "opinion", "score", "✅", "✔", "satisf", "effective"} {
			if strings.Contains(got, word) {
				t.Errorf("report contains %q", word)
			}
		}
		if !strings.Contains(got, "nothing here was verified") {
			t.Error("report lacks the notice")
		}
	}
}

func TestInvalidPeriods(t *testing.T) {
	cases := map[string]struct {
		o    Objective
		want string
	}{
		"end before start":    {Objective{ReviewPeriod, "2026-07-15", "2026-06-30", "2026-01-01"}, "objective.period_end: must be after period_start"},
		"empty period":        {Objective{ReviewPeriod, "2026-07-15", "2026-01-01", "2026-01-01"}, "objective.period_end: must be after period_start"},
		"missing start":       {Objective{ReviewPeriod, "2026-07-15", "", "2026-06-30"}, "objective.period_start: is required"},
		"missing end":         {Objective{ReviewPeriod, "2026-07-15", "2026-01-01", ""}, "objective.period_end: is required"},
		"impossible date":     {Objective{ReviewPeriod, "2026-07-15", "2026-02-30", "2026-06-30"}, "objective.period_start: is not a calendar date"},
		"loose date form":     {Objective{ReviewPeriod, "2026-07-15", "2026-1-1", "2026-06-30"}, "objective.period_start: is not a calendar date"},
		"timestamp":           {Objective{PointInTime, "2026-07-15T00:00:00Z", "", ""}, "objective.as_of: is not a calendar date"},
		"missing as_of":       {Objective{PointInTime, "", "", ""}, "objective.as_of: is required"},
		"period on a point":   {Objective{PointInTime, "2026-07-15", "2026-01-01", "2026-06-30"}, "objective: a point_in_time objective has no period"},
		"unknown type":        {Objective{"type_2", "2026-07-15", "", ""}, "objective.type: must be point_in_time or review_period"},
		"missing type":        {Objective{"", "2026-07-15", "", ""}, "objective.type: must be"},
		"valid review period": {Objective{ReviewPeriod, "2026-03-01", "2026-01-01", "2026-06-30"}, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(demo(t, func(in *Input) { in.Objective = c.o }))
			switch {
			case c.want == "" && err != nil:
				t.Fatal(err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestInvalidInput(t *testing.T) {
	cases := map[string]struct {
		edit func(*Input)
		want string
	}{
		"version":            {func(in *Input) { in.Version = 2 }, "version: must be 1"},
		"service name":       {func(in *Input) { in.Service.Name = "" }, "service.name: is required"},
		"security optional":  {func(in *Input) { in.OptionalCategories = []string{"security"} }, "optional_categories[0]: security is always in scope"},
		"unknown category":   {func(in *Input) { in.OptionalCategories = []string{"speed"} }, "optional_categories[0]: must be"},
		"repeated category":  {func(in *Input) { in.OptionalCategories = []string{"privacy", "privacy"} }, "optional_categories[1]: is listed twice"},
		"unselected":         {func(in *Input) { in.Controls[0].Category = "privacy" }, "controls[0].category: must be security or"},
		"area":               {func(in *Input) { in.Controls[1].Area = "hr" }, "controls[1].area: must be"},
		"duplicate id":       {func(in *Input) { in.Controls[1].ID = "AR-1" }, "controls[1].id: is used by an earlier control"},
		"undated evidence":   {func(in *Input) { in.Controls[0].Evidence[0].Date = "" }, "controls[0].evidence[0].date: is required"},
		"approval sans doc":  {func(in *Input) { in.Controls[2].Design.Approved = "2026-01-01" }, "controls[2].design.approved: needs design.document"},
		"task due":           {func(in *Input) { in.Tasks[0].Due = "soon" }, "tasks[0].due: is not a calendar date"},
		"vendor review date": {func(in *Input) { in.Vendors[0].Reviewed = "12/03/2026" }, "vendors[0].reviewed: is not a calendar date"},
		"control characters": {func(in *Input) { in.Systems[0].Name = "API\n# Heading" }, "systems[0].name: contains control characters"},
		"blank owner":        {func(in *Input) { in.Systems[0].Owner = " " }, "systems[0].owner: starts or ends with a space"},
		"long text":          {func(in *Input) { in.Service.Boundary = strings.Repeat("a", 401) }, "service.boundary: is longer than"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(demo(t, c.edit))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// The values below are synthetic and exist only to trip the screen.
func TestPrivacyScreenRejectsWithoutEchoing(t *testing.T) {
	cases := map[string]struct {
		value string
		set   func(*Input, string)
		field string
	}{
		"address":    {"pat" + "@" + "parcel.example", func(in *Input, s string) { in.Systems[0].Owner = s }, "systems[0].owner"},
		"link":       {"https" + "://wiki.example/policy", func(in *Input, s string) { in.Controls[0].Design.Document = s }, "controls[0].design.document"},
		"credential": {"pass" + "word: synthetic-value", func(in *Input, s string) { in.Controls[0].Evidence[0].Reference = s }, "controls[0].evidence[0].reference"},
		"digest":     {strings.Repeat("0a", 16), func(in *Input, s string) { in.Tasks[0].Title = s }, "tasks[0].title"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(demo(t, func(in *Input) { c.set(in, c.value) }))
			if err == nil || !strings.HasPrefix(err.Error(), c.field+": looks like a credential, link or address") {
				t.Fatalf("got %v", err)
			}
			if strings.Contains(err.Error(), c.value) {
				t.Fatal("error repeats the rejected value")
			}
		})
	}
}

func TestMalformedInputErrorsDoNotEchoContent(t *testing.T) {
	marker := "synthetic-marker-value"
	for name, data := range map[string][]byte{
		"unknown field": []byte(`{"version":1,"` + marker + `":true}`),
		"wrong type":    []byte(`{"version":"` + marker + `"}`),
		"not json":      []byte(marker),
		"trailing":      append(bytes.TrimSpace(Starter), []byte(` "`+marker+`"`)...),
		"too large":     bytes.Repeat([]byte(marker), MaxInputBytes/len(marker)+1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(data)
			if err == nil {
				t.Fatal("accepted")
			}
			if strings.Contains(err.Error(), marker) {
				t.Fatalf("error repeats input: %v", err)
			}
		})
	}
}

func TestInputTextCannotAddMarkup(t *testing.T) {
	got := render(t, demo(t, func(in *Input) {
		in.Systems[0].Name = "<b>API</b> [x](y) **bold** | `code`"
	}))
	if !strings.Contains(got, "- \\<b\\>API\\</b\\> \\[x\\](y) \\*\\*bold\\*\\* \\| \\`code\\`: ") {
		t.Fatalf("markup was not escaped:\n%s", got[:strings.Index(got, "## Vendors")])
	}
}
