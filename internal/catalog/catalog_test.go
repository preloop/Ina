package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmbeddedCatalog(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Controls) != 56 {
		t.Fatalf("got %d controls", len(c.Controls))
	}
	counts := map[string]int{"identity": 5, "change": 10, "data": 5, "supply": 5,
		"availability": 6, "incident": 6, "ai": 14, "vendor": 5}
	for _, d := range domains {
		if n := len(c.Domain(d)); n != counts[d] {
			t.Errorf("%s: %d controls", d, n)
		}
	}
	for _, id := range []string{"AIG-01", "AIG-02", "AIG-03", "AIG-04", "AIG-05", "AVL-02"} {
		if x, ok := c.Get(id); !ok || x.Check != Manual {
			t.Errorf("%s must remain manual", id)
		}
	}
	if x, ok := c.Get("IAM-01"); !ok || x.Check != Automated {
		t.Fatalf("IAM-01 = %+v", x)
	}
}

func TestValidateRejects(t *testing.T) {
	c, _ := Load()
	cases := map[string]func(*Catalog){
		"duplicate id":  func(c *Catalog) { c.Controls[1].ID = c.Controls[0].ID },
		"bad reference": func(c *Catalog) { c.Controls[0].References = []string{"ASVS-5.0:V99"} },
		"check mode":    func(c *Catalog) { c.Controls[0].Check = "inferred" },
		"no evidence":   func(c *Catalog) { c.Controls[0].Evidence = nil },
		"no owner":      func(c *Catalog) { c.Controls[0].OwnerRole = "" },
	}
	for name, mutate := range cases {
		data, _ := json.Marshal(c)
		var copy Catalog
		json.Unmarshal(data, &copy)
		mutate(&copy)
		if err := copy.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Parse([]byte(`{"version":"x"`)); err == nil || !strings.Contains(err.Error(), "catalog") {
		t.Error("malformed json accepted")
	}
}

type fake map[string]Result

func (f fake) Evaluate(x Control) Result { return f[x.ID] }

func TestEvaluateNeverInfersPass(t *testing.T) {
	c, _ := Load()
	got := c.Evaluate(fake{
		"IAM-01": {Status: "pass", Evidence: []string{"sha256:synthetic"}},
		"IAM-02": {Status: "pass"},
		"IAM-03": {Status: "fail"},
		"IAM-04": {Status: "mapped"},
	})
	want := map[string]string{"IAM-01": "pass", "IAM-02": "unknown", "IAM-03": "fail",
		"IAM-04": "unknown", "VEN-05": "unknown"}
	for _, r := range got {
		if w, ok := want[r.ControlID]; ok && r.Status != w {
			t.Errorf("%s = %s, want %s", r.ControlID, r.Status, w)
		}
	}
}
