// Command ina-weekly evaluates one offline weekly evidence snapshot.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	idPattern     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)
	utcPattern    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
	errInvalid    = errors.New("invalid weekly input")
)

type report struct {
	Service          string     `json:"service"`
	Week             string     `json:"week"`
	AsOf             string     `json:"as_of"`
	ArtifactVerified bool       `json:"artifact_verified"`
	Controls         []decision `json:"controls"`
}

type decision struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type count int64

func (c *count) UnmarshalJSON(data []byte) error {
	if string(data) == `""` {
		*c = 0
		return nil
	}
	return json.Unmarshal(data, (*int64)(c))
}

type evidence struct {
	id, claim, owner, environment, hash, result string
	observed, expires                           string
	population, sample                          count
}

// Decode exact keys once. Struct decoding alone accepts case variants and
// silently overwrites duplicate fields.
func object(data []byte, fields map[string]any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errInvalid
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return errInvalid
		}
		name, ok := key.(string)
		dst := fields[name]
		if !ok || dst == nil || d.Decode(dst) != nil {
			return errInvalid
		}
		delete(fields, name)
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return errInvalid
	}
	return nil
}

func timestamp(s string) (time.Time, bool) {
	if !utcPattern.MatchString(s) {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

func (e evidence) status(week, asOf time.Time, verified bool) string {
	observed, ok := timestamp(e.observed)
	expires, dated := timestamp(e.expires)
	if !ok || !dated || !expires.After(observed) || observed.After(asOf) ||
		strings.TrimSpace(e.owner) == "" || strings.TrimSpace(e.claim) == "" ||
		strings.TrimSpace(e.environment) == "" || !digestPattern.MatchString(e.hash) ||
		e.sample <= 0 || e.sample > e.population {
		return "unknown"
	}
	switch e.result {
	case "met":
		if e.sample != e.population {
			return "unknown"
		}
	case "exception":
		// A single observed failure is informative even without a release link.
	default:
		return "unknown"
	}
	if observed.Before(week) || !expires.After(asOf) {
		return "stale"
	}
	if !observed.Before(week.AddDate(0, 0, 7)) || (e.result == "met" && !verified) {
		return "unknown"
	}
	return e.result
}

func evaluate(data []byte) (report, error) {
	var r report
	var oss, ee, tested, deployed string
	var controls []json.RawMessage
	if !utf8.Valid(data) || object(data, map[string]any{
		"service": &r.Service, "week": &r.Week, "as_of": &r.AsOf,
		"oss_sha": &oss, "ee_sha": &ee, "tested_digest": &tested, "deployed_digest": &deployed,
		"controls": &controls,
	}) != nil {
		return report{}, errInvalid
	}
	week, err := time.Parse(time.DateOnly, r.Week)
	asOf, ok := timestamp(r.AsOf)
	if err != nil || week.Weekday() != time.Monday || !ok || week.After(asOf) ||
		!idPattern.MatchString(r.Service) || controls == nil {
		return report{}, errInvalid
	}
	r.ArtifactVerified = commitPattern.MatchString(oss) && commitPattern.MatchString(ee) &&
		digestPattern.MatchString(tested) && tested == deployed
	r.Controls = make([]decision, 0, len(controls))
	seen := make(map[string]bool)
	for _, raw := range controls {
		var e evidence
		if object(raw, map[string]any{
			"id": &e.id, "claim": &e.claim, "owner": &e.owner, "environment": &e.environment,
			"population": &e.population, "sample": &e.sample, "observed_at": &e.observed,
			"expires_at": &e.expires, "evidence_hash": &e.hash, "result": &e.result,
		}) != nil || !idPattern.MatchString(e.id) || seen[e.id] {
			return report{}, errInvalid
		}
		seen[e.id] = true
		r.Controls = append(r.Controls, decision{e.id, e.status(week, asOf, r.ArtifactVerified)})
	}
	slices.SortFunc(r.Controls, func(a, b decision) int { return strings.Compare(a.ID, b.ID) })
	return r, nil
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 0 {
		return errInvalid
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	r, err := evaluate(data)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(r)
}

func main() {
	if run(os.Args[1:], os.Stdin, os.Stdout) != nil {
		fmt.Fprintln(os.Stderr, "ina-weekly: unable to process weekly input")
		os.Exit(1)
	}
}
