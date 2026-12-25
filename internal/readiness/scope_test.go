package readiness

import (
	"ina.sh/ina/internal/catalog"
	"slices"
	"strings"
	"testing"
)

func TestCatalogCrosswalk(t *testing.T) {
	// Identifier inventory checked against TSP section 100 (see docs/readiness.md).
	checked := strings.Fields("CC3.2 CC5.1 CC6.1 CC6.2 CC6.3 CC6.5 CC6.7 CC7.1 CC7.2 CC7.3 CC7.4 CC7.5 CC8.1 CC9.1 CC9.2 A1.1 A1.2 A1.3 C1.1 C1.2 PI1.1 PI1.3 PI1.4 P4.3 P6.1 P6.4")
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(crosswalk) != len(cat.Controls) {
		t.Fatal("crosswalk and catalog diverged")
	}
	for _, c := range cat.Controls {
		m := crosswalk[c.ID]
		if !strings.HasPrefix(m.common, "CC") || m.why == "" || strings.ContainsAny(m.why, "\n|") {
			t.Errorf("incomplete mapping for %s", c.ID)
		}
		if c.Check == catalog.Manual && method(c) != "People or policy" {
			t.Error(c.ID)
		}
		for _, id := range strings.Fields(m.common + " " + m.optional) {
			if !slices.Contains(checked, id) {
				t.Errorf("%s has unchecked identifier %s", c.ID, id)
			}
		}
	}
}

func TestWorkbook(t *testing.T) {
	in, err := Parse(Demo)
	if err != nil {
		t.Fatal(err)
	}
	book := Workbook(in)
	for _, s := range []string{"Assumptions to validate", "team · recovery", "carve out", "Include: Operators", "Exclude: No model", "Review needed", "Missing link", "People or policy", "CC7.5, A1.3", "CC6.5, C1.2", "Privacy — outside scope"} {
		if !strings.Contains(book, s) {
			t.Error(s)
		}
	}
	for key, id := range map[string]string{"privacy": "P4.3", "processing_integrity": "PI1.1", "availability": "A1.3", "confidentiality": "C1.2"} {
		in.OptionalCategories = nil
		if strings.Contains(Workbook(in), id) {
			t.Error("unselected", id)
		}
		in.OptionalCategories = []string{key}
		if !strings.Contains(Workbook(in), id) {
			t.Error("selected", id)
		}
	}
}

func TestScopeValidation(t *testing.T) {
	for _, edit := range []func(*Input){
		func(in *Input) { in.Scope.DataFlow = "https" + "://example.invalid" },
		func(in *Input) { in.Applicability[0].CatalogID = "missing" },
		func(in *Input) { in.Applicability[0].ControlID = "missing" },
		func(in *Input) { in.Applicability[0].Decision = "exclude" },
		func(in *Input) { in.Applicability[1] = in.Applicability[0] },
		func(in *Input) { in.Applicability[0].Reason = "" },
		func(in *Input) { in.Vendors[0].Method = "missing" },
		func(in *Input) { in.Scope.Responsibilities[0].Activity = "missing" },
		func(in *Input) { in.Systems[0].Kind = "missing" },
	} {
		if _, err := Parse(demo(t, edit)); err == nil {
			t.Fatal("invalid scope accepted")
		}
	}
}
