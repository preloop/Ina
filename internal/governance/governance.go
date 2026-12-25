// Package governance compares a single sanitized test trace to a declared policy.
package governance

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

//go:embed report.html
var page string

var layout = template.Must(template.New("governance").Parse(page))

type binding struct {
	Revision string `json:"revision"`
	Agent    string `json:"agent"`
	Dataset  string `json:"dataset"`
	Scope    string `json:"scope"`
	Commit   string `json:"commit"`
}

type policy struct {
	binding
	ReadTool  string `json:"read_tool"`
	WriteTool string `json:"write_tool"`
	Read      string `json:"read"`
	Write     string `json:"write"`
}

type event struct {
	binding
	Operation string `json:"operation"`
	Tool      string `json:"tool"`
	Request   string `json:"request"`
	Actor     string `json:"actor"`
	Decision  string `json:"decision"`
	At        string `json:"at"`
}

type sample struct {
	Sanitized bool   `json:"sanitized"`
	Source    string `json:"source"`
	Policy    policy `json:"policy"`
	Read      event  `json:"read"`
	Hold      event  `json:"hold"`
	Approval  event  `json:"approval"`
	Release   event  `json:"release"`
}

var (
	utc    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
	field  = regexp.MustCompile(`^[a-z_]+$`)
	number = regexp.MustCompile(`^[1-9][0-9]{0,5}$`)
	sha    = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

func alias(value, prefix string) bool {
	return strings.HasPrefix(value, prefix) && number.MatchString(value[len(prefix):])
}

func (p policy) valid() bool {
	return alias(p.Revision, "policy-") && alias(p.Agent, "actor-") &&
		alias(p.Dataset, "data-") && alias(p.Scope, "test-") && sha.MatchString(p.Commit) &&
		alias(p.ReadTool, "tool-") && alias(p.WriteTool, "tool-") &&
		p.Read == "allow" && p.Write == "require_approval"
}

func (e event) matches(p policy, operation, tool, decision, actor string) bool {
	return e.binding == p.binding && e.Operation == operation && e.Tool == tool &&
		e.Decision == decision && e.Actor == actor && alias(e.Request, "req-")
}

func (e event) timestamp() time.Time {
	return timestamp(e.At)
}

func timestamp(value string) time.Time {
	if !utc.MatchString(value) {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (s sample) gaps() (string, string) {
	p := s.Policy
	r, h, a, w := s.Read, s.Hold, s.Approval, s.Release
	held, approved, released := h.timestamp(), a.timestamp(), w.timestamp()
	var read, write string
	if !r.matches(p, "read", p.ReadTool, "allow", p.Agent) || r.timestamp().IsZero() {
		read = "Supply a dated read allow decision matching the policy and assignment."
	}
	switch {
	case !h.matches(p, "write", p.WriteTool, "require_approval", p.Agent):
		write = "Missing or mismatched approval requirement for the write."
	case !alias(a.Actor, "actor-") || a.Actor == p.Agent || !a.matches(p, "write", p.WriteTool, "approve", a.Actor):
		write = "Supply a matching approval from a distinct actor."
	case !w.matches(p, "write", p.WriteTool, "allow", p.Agent):
		write = "Missing or mismatched final write allow decision."
	case h.Request != a.Request || h.Request != w.Request || h.Request == r.Request:
		write = "Link all three write records to one request distinct from the read."
	case held.IsZero() || approved.IsZero() || released.IsZero() ||
		!held.Before(approved) || !approved.Before(released):
		write = "Supply UTC timestamps in strict order for hold, approval and release."
	}
	return read, write
}

// Reject duplicate and case-variant keys before decoding. Only the hosted
// evidence schema admits an array, and only for the list of votes.
func uniqueObject(d *json.Decoder, hosted bool) bool {
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] ||
			(!field.MatchString(name) && !(hosted && name == "input_sha256")) {
			return false
		}
		seen[name] = true
		v, err := d.Token()
		if err != nil || v == json.Delim('{') && !uniqueObject(d, hosted) {
			return false
		}
		if v == json.Delim('[') {
			if !hosted || name != "votes" {
				return false
			}
			for d.More() {
				start, err := d.Token()
				if err != nil || start != json.Delim('{') || !uniqueObject(d, false) {
					return false
				}
			}
			if end, err := d.Token(); err != nil || end != json.Delim(']') {
				return false
			}
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

func decodeObject(data []byte, dst any, hosted bool) bool {
	tokens := json.NewDecoder(bytes.NewReader(data))
	first, _ := tokens.Token()
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return first == json.Delim('{') && uniqueObject(tokens, hosted) &&
		d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

func parse(data []byte) (sample, error) {
	var s sample
	if !decodeObject(data, &s, false) ||
		!s.Sanitized || (s.Source != "synthetic" && s.Source != "test") || !s.Policy.valid() {
		return sample{}, errors.New("expected a sanitized synthetic or test sample with a complete policy (see docs/governance.md)")
	}
	return s, nil
}

const usage = "ina governance -input SAMPLE.json -out REPORT.html " +
	"[-hosted-evidence RECORD.json -oss-sha SHA [-as-of UTC]]"

// Run creates a new owner-only report and prints a bounded summary.
func Run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("governance", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	input := flags.String("input", "", "")
	dest := flags.String("out", "", "")
	evidence := flags.String("hosted-evidence", "", "")
	pin := flags.String("oss-sha", "", "")
	at := flags.String("as-of", time.Now().UTC().Format(time.RFC3339Nano), "")
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		_, err = fmt.Fprintln(out, usage)
		return err
	}
	if err != nil || flags.NArg() != 0 || *input == "" || *dest == "" {
		return errors.New(usage)
	}
	var s sample
	var hosted *Receipt
	// Explicit empty hosted flags must never fall back to a local match.
	var hostedRequested bool
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "hosted-evidence" || f.Name == "oss-sha" || f.Name == "as-of" {
			hostedRequested = true
		}
	})
	if hostedRequested {
		asOf := timestamp(*at)
		if asOf.IsZero() {
			return errors.New("supply -as-of as a UTC timestamp ending in Z")
		}
		hosted = new(Receipt)
		s, *hosted, err = loadHosted(*input, *evidence, *pin, "local", asOf)
	} else {
		data, readErr := readInput(*input)
		if readErr != nil {
			return readErr
		}
		s, err = parse(data)
	}
	if err != nil {
		return err
	}
	read, write := s.gaps()
	label := "Supplied test sample"
	if s.Source == "synthetic" {
		label = "Synthetic demonstration"
	} else if hosted != nil {
		label = "Supplied hosted sample"
	}
	var html bytes.Buffer
	if err := layout.Execute(&html, struct {
		sample
		Label, ReadGap, WriteGap string
		Hosted                   *Receipt
	}{s, label, read, write, hosted}); err != nil {
		return errors.New("cannot render report")
	}
	target, err := os.OpenFile(*dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("cannot create report; choose a new file")
	}
	_, err = target.Write(html.Bytes())
	if closeErr := target.Close(); err != nil || closeErr != nil {
		return errors.New("cannot write report")
	}
	if hosted != nil {
		if hosted.HostedCoverage {
			_, err = fmt.Fprintf(out, "%s · one hosted sample verified · %s decision · deployment observed %s the sample\n",
				label, hosted.DecisionMode, hosted.DeploymentTiming)
		} else {
			_, err = fmt.Fprintf(out, "%s · hosted sample incomplete · %s\n", label, hosted.Reason)
		}
		return err
	}
	status := func(gap string) string {
		if gap != "" {
			return "incomplete"
		}
		return "matched"
	}
	_, err = fmt.Fprintf(out, "%s · assigned read %s · approval-gated write %s\n", label, status(read), status(write))
	return err
}

func readInput(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open input file")
	}
	defer f.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("cannot read input within 1 MiB")
	}
	return data, nil
}
