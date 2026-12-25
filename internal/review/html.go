package review

import (
	"bytes"
	"errors"
	"html/template"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	idPattern    = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	modelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:+-]{0,79}$`)
)

func plain(s string) bool {
	return len(s) <= 300 && utf8.ValidString(s) && strings.TrimSpace(s) != "" && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) == -1
}

func valid(r Record) bool {
	parts := strings.Split(r.Repo, "/")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if !namePattern.MatchString(part) {
			return false
		}
	}
	_, err := time.Parse(time.RFC3339, r.Time)
	if err != nil || !strings.HasSuffix(r.Time, "Z") || len(r.Time) > 30 || !modelPattern.MatchString(r.Model) || len(r.Findings) > 24 {
		return false
	}
	if r.SHA != "unknown" && !shaPattern.MatchString(r.SHA) {
		return false
	}
	switch r.Dirty {
	case "yes", "no", "unknown":
	default:
		return false
	}
	switch r.Harness {
	case "builtin", "ollama", "local", "codex", "claude":
	default:
		return false
	}
	for _, f := range r.Findings {
		if len(f.ID) > 100 || !idPattern.MatchString(f.ID) || !plain(f.Evidence) || !plain(f.Action) {
			return false
		}
		switch f.Status {
		case "pass", "gap", "unknown":
		default:
			return false
		}
	}
	return true
}

// HTML renders a portable, script-free report. Validation cannot establish
// whether user-supplied prose is accurate or appropriate to share.
func HTML(r Record) ([]byte, error) {
	if !valid(r) {
		return nil, errors.New("invalid review record")
	}
	counts := map[string]int{"gap": 0, "unknown": 0, "pass": 0}
	for _, f := range r.Findings {
		counts[f.Status]++
	}
	var out bytes.Buffer
	err := report.Execute(&out, struct {
		Record
		Counts map[string]int
	}{r, counts})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

var report = template.Must(template.New("review").Funcs(template.FuncMap{
	"title": func(s string) string {
		if s == "ci-tests" {
			return "CI tests"
		}
		return strings.ToUpper(s[:1]) + strings.ReplaceAll(s[1:], "-", " ")
	},
}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Repo}} · Ina assurance review</title>
<style>
*{box-sizing:border-box}
body{margin:0;background:#10161e;color:#edf3fa;font:16px/1.5 system-ui,sans-serif}
main{width:min(980px,92%);margin:46px auto;overflow-wrap:anywhere}
header{border-top:3px solid #65ddd0;padding-top:20px}
small,dt,b{font:600 12px/1.6 ui-monospace,monospace;text-transform:uppercase;letter-spacing:.09em}
small{color:#65ddd0}h1{font-size:clamp(28px,5vw,46px);margin:6px 0 18px;line-height:1.2}
dl,section{display:flex;flex-wrap:wrap;gap:14px 36px}
dt,p,aside{color:#b5c5d6}dd{margin:0;font:14px/1.7 ui-monospace,monospace}
dl div:first-child{width:100%}section{margin:28px 0 16px;gap:10px}
section div{flex:1;background:#192330;padding:12px 18px;border-radius:8px}
strong{font-size:26px;margin-right:8px}
.gap{color:#ffb98a}.pass{color:#7ee4bf}.unknown{color:#bdd1ff}
aside{font-size:14px;margin-bottom:32px}
article{border-top:1px solid #344456;padding:21px 0;break-inside:avoid}
h2{font-size:20px;margin:0}b{float:right;border:1px solid;border-radius:5px;padding:2px 9px;margin-left:10px}
p{margin:8px 0}article div{border-left:2px solid #65ddd0;padding-left:13px}
@media print{body{background:white}body,p,dt,aside,small,.pass,.gap,.unknown{color:black}section div{background:#eee}}
</style></head>
<body><main><header><small>Ina / Assurance review</small><h1>{{.Repo}}</h1>
<dl><div><dt>Commit SHA</dt><dd>{{.SHA}}</dd></div>
<div><dt>Dirty</dt><dd>{{.Dirty}}</dd></div><div><dt>Time (UTC)</dt><dd>{{.Time}}</dd></div>
<div><dt>Harness</dt><dd>{{.Harness}}</dd></div><div><dt>Model</dt><dd>{{.Model}}</dd></div></dl></header>
<section aria-label="Finding totals">{{range $status,$n := .Counts}}<div class="{{$status}}"><strong>{{$n}}</strong>{{if eq $status "gap"}}gaps{{else if eq $status "pass"}}passed{{else}}unknown{{end}}</div>{{end}}</section>
<aside>Untrusted self-report. Pass means a control signal was observed. Gap means expected evidence was missing. Unknown means coverage was unclear or inapplicable.
The built-in review samples local files and common workflow syntax. It skips nested repositories and common test, fixture, example, dependency and build directories. Dirty state uses index metadata and can overstate changes. No CI runs, remote settings or recovery outcomes were independently verified.</aside>
{{range .Findings}}<article><b class="{{.Status}}">{{.Status}}</b><h2>{{title .ID}}</h2>
<p>{{.Evidence}}</p>{{$loc := index $.Private .ID}}{{if $loc.Paths}}
<small>Private · {{$loc.Reason}} (showing {{len $loc.Paths}} of {{$loc.Total}})</small>
<ul>{{range $loc.Paths}}<li><code>{{.}}</code></li>{{end}}</ul>{{end}}
<div>{{.Action}}</div></article>{{end}}
</main></body></html>`))
