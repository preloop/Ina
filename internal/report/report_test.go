package report

import (
	"bytes"
	"encoding/json"
	"ina.sh/ina/internal/control"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExamples(test *testing.T) {
	for _, name := range []string{"project-1", "project-2", "project-3"} {
		dir := filepath.Join("../../docs/examples", name)
		data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		var manifest Manifest
		if err != nil || json.Unmarshal(data, &manifest) != nil {
			test.Fatal(name)
		}
		manifest.Summary = control.Count(manifest.Results, manifest.Complete)
		for file, expected := range map[string][]byte{"report.pdf": PDF(manifest.Sections(false)), "report.html": HTML(manifest.Sections(false)), "preview.html": HTML(manifest.Sections(true))} {
			got, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil || !bytes.Equal(got, expected) {
				test.Fatal(name, file)
			}
		}
	}
}

func TestParity(test *testing.T) {
	dir, _ := NewDir(test.TempDir())
	manifest := Manifest{Scope: "<script>bad()</script>", Summary: control.Summary{Verified: "1/2", Coverage: "50.0%"}}
	if err := Write(dir, manifest); err != nil {
		test.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "report.pdf", "report.html", "preview.html"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			test.Fatal(name)
		}
		data, _ := os.ReadFile(path)
		text := string(data)
		if !strings.Contains(text, "1/2") || !strings.Contains(text, "50.0%") || strings.HasSuffix(name, "html") && strings.Contains(text, "<script>") || name == "preview.html" && strings.Contains(text, "bad") {
			test.Fatal(name)
		}
	}
	if !strings.Contains(string(PDF([]Section{{Title: strings.Repeat("d", 5000)}})), "Page 2 of 2") {
		test.Fatal("overflow")
	}
	failed := test.TempDir()
	os.Mkdir(filepath.Join(failed, "report.pdf"), 0700)
	if Write(failed, manifest) != ErrPDF {
		test.Fatal("failure code")
	}
	for _, name := range []string{"report.html", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(failed, name)); err != nil {
			test.Fatal(err)
		}
	}
}

func TestBlockedReport(test *testing.T) {
	results := []control.Result{{ID: "ci", Status: "fail", Mandatory: true, Reason: "Recorded failure", Next: "Record the next outcome."}}
	manifest := Manifest{Complete: true, Results: results, Summary: control.Count(results, true)}
	sections := manifest.Sections(false)
	for _, rendered := range []string{string(HTML(sections)), string(PDF(sections))} {
		for _, required := range []string{"Recorded failure needs attention", "BLOCKED: ci: fail", "Continuous integration", "Record the next outcome.", "Reading the counts"} {
			if !strings.Contains(rendered, required) {
				test.Fatal(required)
			}
		}
		if strings.Contains(rendered, "Complete: true") {
			test.Fatal("ambiguous outcome")
		}
	}
}
