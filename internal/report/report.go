package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ina.sh/ina/internal/agent"
	"ina.sh/ina/internal/catalog/local"
	"ina.sh/ina/internal/control"
	"ina.sh/ina/internal/pack"
)

const Limits = "Self-reported evidence only. No independent assurance or remote verification. Compare only the same scope and pack."

var names = map[string]string{"lock": "Dependency records", "ci": "Continuous integration", "policy": "Security reporting policy", "provenance": "Release provenance", "restore": "Restore rehearsal"}

func (manifest Manifest) Outcome() string {
	if !manifest.Complete {
		return "Inventory incomplete"
	}
	if manifest.Summary.Failed > 0 {
		return "Recorded failure needs attention"
	}
	if len(manifest.Summary.Blockers) > 0 {
		return "Required evidence missing"
	}
	if manifest.Summary.Unknown > 0 {
		return "Evidence gaps remain"
	}
	if manifest.Summary.Applicable == 0 {
		return "No applicable controls"
	}
	return "All applicable records present"
}

type Manifest struct {
	Suggestions                                                     []agent.Citation `json:",omitempty"`
	Schema                                                          int
	Evaluator, Scope, Revision, Dirty, Agent, Analysis, Limitations string
	Time                                                            time.Time
	Pack                                                            pack.Selection
	Complete                                                        bool
	Results                                                         []control.Result
	Summary                                                         control.Summary
}

type Section struct {
	Title string
	Lines []string
}

func (manifest Manifest) Sections(preview bool) []Section {
	totals := manifest.Summary
	title := manifest.Outcome()
	if preview {
		title = "Local preview - not published"
	}
	lines := []string{fmt.Sprintf("Verified %s    /    Coverage %s", totals.Verified, totals.Coverage), fmt.Sprintf("Pass %d    /    Fail %d    /    Unknown %d    /    Excluded %d", totals.Passed, totals.Failed, totals.Unknown, totals.Excluded)}
	if preview {
		lines = append(lines, manifest.Outcome())
	}
	for _, blocker := range totals.Blockers {
		lines = append(lines, "BLOCKED: "+blocker)
	}
	lines = append(lines, manifest.Limitations)
	sections := []Section{{title, lines}}
	records := []string{manifest.Time.UTC().Format(time.RFC3339), fmt.Sprintf("Pack %d | Freshness: %s", manifest.Pack.Version, manifest.Pack.Freshness), "SHA256: " + manifest.Pack.Digest}
	if !preview {
		records = append(records, manifest.Scope, "Revision: "+manifest.Revision, "Dirty: "+manifest.Dirty, "Evaluator: "+manifest.Evaluator, "Agent: "+manifest.Agent+" - "+manifest.Analysis)
	}
	var evidence []string
	for _, result := range manifest.Results {
		label := names[result.ID] + "   /   " + result.ID + " / " + result.Status
		if result.Mandatory {
			label += " (mandatory)"
		}
		details := []string{result.Reason}
		if result.Next != "" {
			details = append(details, "Next: "+result.Next)
		}
		if !preview {
			for _, item := range result.Evidence {
				evidence = append(evidence, item.ID+": "+item.Digest)
			}
		}
		sections = append(sections, Section{label, details})
	}
	sections = append(sections, Section{"Record details", records}, Section{"Reading the counts", []string{"Verified counts passes over applicable controls. Coverage includes passes and failures.", "Unknown means evidence was missing or inconclusive. Exclusions do not count.", "Processing can finish with blockers. These figures are not a security probability."}})
	if len(evidence) > 0 {
		sections = append(sections, Section{"Evidence fingerprints / SHA-256", evidence})
	}
	if !preview && len(manifest.Suggestions) > 0 {
		var advice []string
		for _, citation := range manifest.Suggestions {
			advice = append(advice, citation.Control+" / "+citation.Evidence+": "+citation.Action)
		}
		sections = append(sections, Section{"Review suggestions - not scored", advice})
	}
	return sections
}

var page = template.Must(template.New("report").Funcs(template.FuncMap{"starts": strings.HasPrefix, "has": strings.Contains}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<title>Private evidence inventory</title><style>
*{box-sizing:border-box}body{background:#0b1421;color:#d9e3ed;font:16px/1.55 system-ui;margin:2rem auto;max-width:58rem;padding:0 1rem;overflow-wrap:anywhere}
header{color:#8ce4cf;letter-spacing:.16em;font-size:.8rem;font-weight:700;margin-bottom:1.2rem}section{border:1px solid #36465c;border-left:4px solid #637b99;background:#111f30;border-radius:12px;padding:1.2rem 1.6rem;margin:.9rem 0;break-inside:avoid}
section:first-of-type{background:#162b40;border-left-color:#8ce4cf}h1,h2{line-height:1.25;color:#fafcff;margin:0 0 .6rem}h1{font-size:clamp(1.6rem,4vw,2.1rem)}h2{font-size:1.1rem}p{margin:.35rem 0}strong,.fail h2{color:#ffb69e}.fail{border-left-color:#ff9878}.unknown{border-left-color:#f5ca6e}.unknown h2{color:#ffe09e}.pass{border-left-color:#8ce4cf}.pass h2,.next{color:#8ce4cf}section:first-of-type p:first-of-type{font-size:1.25rem;font-weight:600}.digest{font:14px/1.6 monospace} @media print{body,section,section:first-of-type{color:#142238;background:white}h1,h2,section h2,strong,.next,header{color:#142238!important}}
</style></head><body><main><header>INA &nbsp; / &nbsp; PRIVATE EVIDENCE INVENTORY</header>
{{range $index,$section:=.}}<section class="{{if has .Title "/ fail"}}fail{{else if has .Title "/ unknown"}}unknown{{else if has .Title "/ pass"}}pass{{end}}" aria-labelledby="section-{{$index}}">
{{if $index}}<h2 id="section-{{$index}}">{{.Title}}</h2>{{else}}<h1 id="section-0">{{.Title}}</h1>{{end}}
{{range .Lines}}<p class="{{if starts . "Next:"}}next{{else if gt (len .) 70}}digest{{end}}">{{if starts . "BLOCKED:"}}<strong>{{.}}</strong>{{else}}{{.}}{{end}}</p>
{{end}}</section>
{{end}}</main></body></html>
`))

func HTML(sections []Section) []byte {
	var buffer bytes.Buffer
	if err := page.Execute(&buffer, sections); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

func Write(dir string, manifest Manifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	sections := manifest.Sections(false)
	view, err := local.Evaluate(local.Input{Collected: manifest.Time, Revision: manifest.Revision, Scan: append([]control.Result{}, manifest.Results...)}, manifest.Time)
	if err != nil {
		return err
	}
	if err := catalogJSON(dir, view); err != nil {
		return err
	}
	sections = append(sections, CatalogSections(view)...)
	for name, content := range map[string][]byte{"manifest.json": append(data, '\n'), "report.html": HTML(sections), "preview.html": HTML(manifest.Sections(true))} {
		if err := pack.Atomic(filepath.Join(dir, name), content); err != nil {
			return err
		}
	}
	if err := pack.Atomic(filepath.Join(dir, "report.pdf"), PDF(sections)); err != nil {
		return ErrPDF
	}
	return nil
}

var ErrPDF = fmt.Errorf("PDF unavailable")

func NewDir(parent string) (string, error) { return os.MkdirTemp(parent, "ina-") }

func wrap(text string) []string {
	text = strings.Map(func(char rune) rune {
		if char < 32 || char > 126 {
			return '?'
		}
		return char
	}, text)
	var lines []string
	for len(text) > 84 {
		cut := strings.LastIndexByte(text[:85], ' ')
		if cut <= 0 {
			cut = 84
		}
		lines = append(lines, text[:cut])
		text = strings.TrimSpace(text[cut:])
	}
	return append(lines, text)
}

type line struct {
	text  string
	title bool
}

func PDF(sections []Section) []byte {
	pages := [][]line{{}}
	for _, section := range sections {
		var lines []line
		for _, part := range wrap(section.Title) {
			lines = append(lines, line{part, true})
		}
		for _, text := range section.Lines {
			for _, part := range wrap(text) {
				lines = append(lines, line{text: part})
			}
		}
		lines = append(lines, line{})
		if (section.Title == "Record details" || len(pages[len(pages)-1])+len(lines) > 40) && len(pages[len(pages)-1]) > 0 {
			pages = append(pages, nil)
		}
		for _, line := range lines {
			if len(pages[len(pages)-1]) == 40 {
				pages = append(pages, nil)
			}
			pages[len(pages)-1] = append(pages[len(pages)-1], line)
		}
	}
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>"}
	var kids []string
	escape := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	for index, lines := range pages {
		var stream strings.Builder
		fmt.Fprint(&stream, "0.06 0.15 0.23 rg 0 730 612 62 re f 0.3 0.84 0.72 rg 48 747 5 24 re f\nBT /F2 13 Tf 1 1 1 rg 66 755 Td (INA    /    PRIVATE EVIDENCE INVENTORY) Tj ET\n")
		for row, entry := range lines {
			font, color := "F1 10", "0.1 0.18 0.25"
			height := 700 - row*16
			if entry.title && len(entry.text) <= 60 {
				font = "F2 13"
				color = "0.02 0.35 0.32"
				if row == 0 && len(entry.text) <= 40 {
					font = "F2 17"
				}
				if strings.Contains(entry.text, "/ fail") {
					color = "0.65 0.13 0.07"
				}
			}
			if strings.HasPrefix(entry.text, "BLOCKED:") {
				color = "0.65 0.13 0.07"
				fmt.Fprintf(&stream, "1 0.94 0.89 rg 42 %d 528 16 re f\n", height-4)
			}
			fmt.Fprintf(&stream, "BT /%s Tf %s rg 48 %d Td (%s) Tj ET\n", font, color, height, escape.Replace(entry.text))
		}
		fmt.Fprintf(&stream, "0.1 0.2 0.3 rg 48 55 516 1 re f BT /F1 10 Tf 48 36 Td (Local only   /   Self-reported) Tj 438 0 Td (Page %d of %d) Tj ET\n", index+1, len(pages))
		number := len(objects) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", number))
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", number+1), fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " "))
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for index, object := range objects {
		offsets = append(offsets, output.Len())
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return output.Bytes()
}
