package report

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/catalog/local"
	"ina.sh/ina/internal/control"
	"ina.sh/ina/internal/pack"
)

// Compare the same golden status projection across all three renderings.
// Timestamps, PDF object offsets and optional fields are presentation details.
func TestCatalogGolden(t *testing.T) {
	collected := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, tree, want string
		age              time.Duration
	}{
		{"clean", "clean", "5/5 CHG-02/pass SUP-01/pass SUP-03/pass AVL-06/pass INC-06/pass", 0},
		{"incomplete", "incomplete", "0/5 CHG-02/unknown SUP-01/unknown SUP-03/unknown AVL-06/unknown INC-06/unknown", 0},
		{"expired", "clean", "0/5 CHG-02/unknown SUP-01/unknown SUP-03/unknown AVL-06/unknown INC-06/unknown", 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := os.OpenRoot("../../testdata/" + tc.tree)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			selected := pack.Preview(t.TempDir(), 0, collected)
			results, _ := control.Evaluate(root, selected.Rules, collected, nil)
			r, err := local.Evaluate(local.Input{Collected: collected, Scan: results}, collected.Add(tc.age))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := WriteCatalog(dir, r); err != nil {
				t.Fatal(err)
			}
			read := func(suffix string) string {
				name := filepath.Join(dir, "catalog."+suffix)
				info, err := os.Stat(name)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatal(suffix)
				}
				b, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			var view local.Report
			if json.Unmarshal([]byte(read("json")), &view) != nil {
				t.Fatal("invalid catalog")
			}
			got := fmt.Sprintf("%d/%d", view.Decided, view.Applicable)
			for _, row := range view.Results {
				if row.Applicability == "in scope" {
					got += " " + row.ID + "/" + row.Status
				}
			}
			if got != tc.want {
				t.Fatal(got)
			}
			for _, text := range []string{read("html"), read("pdf")} {
				for _, want := range strings.Fields(tc.want) {
					if !strings.Contains(text, want) && !strings.Contains(text, strings.ReplaceAll(want, "/", " / ")) {
						t.Fatal(want)
					}
				}
				for _, want := range []string{"Unknown / manual", "Unknown / no local adapter", "First-party evidence", "paths excluded", "age " + tc.age.String()} {
					if !strings.Contains(text, want) {
						t.Fatal(want)
					}
				}
			}
		})
	}
}

func TestScanCatalogDoesNotChangeV1(t *testing.T) {
	fixture, err := os.ReadFile("../../docs/examples/project-1/manifest.json")
	var m Manifest
	if err != nil || json.Unmarshal(fixture, &m) != nil {
		t.Fatal("invalid fixture")
	}
	dir := t.TempDir()
	if err := Write(dir, m); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"catalog.json", "report.html", "report.pdf", "preview.html", "manifest.json"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(b), "SUP-01") != (name != "preview.html" && name != "manifest.json") {
			t.Fatal(name)
		}
	}
}
