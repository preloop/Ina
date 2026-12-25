package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"ina.sh/ina/internal/engagement"
	"ina.sh/ina/internal/extfindings"
)

var errUsage = errors.New("usage")

// options reads "-name value" pairs. A "?" prefix marks an optional name, "*"
// one that may repeat and "!" a switch. Arguments are never echoed.
func options(args []string, spec string) (map[string][]string, error) {
	kinds, got := map[string]byte{}, map[string][]string{}
	for _, name := range strings.Fields(spec) {
		kind := byte('=')
		if strings.ContainsRune("?*!", rune(name[0])) {
			kind, name = name[0], name[1:]
		}
		kinds[name] = kind
	}
	for i := 0; i < len(args); i++ {
		name, dashed := strings.CutPrefix(args[i], "-")
		kind, known := kinds[name]
		if !dashed || !known || len(got[name]) > 0 && kind != '*' {
			return nil, errUsage
		}
		if kind == '!' {
			got[name] = []string{"yes"}
			continue
		}
		if i++; i == len(args) || args[i] == "" {
			return nil, errUsage
		}
		got[name] = append(got[name], args[i])
	}
	for name, kind := range kinds {
		if kind == '=' && len(got[name]) == 0 {
			return nil, errUsage
		}
	}
	return got, nil
}

func first(o map[string][]string, name string) string {
	if len(o[name]) == 0 {
		return ""
	}
	return o[name][0]
}

// asOf lets a read-only view describe an explicit moment.
func asOf(o map[string][]string) (time.Time, error) {
	if first(o, "as-of") == "" {
		return time.Now().UTC(), nil
	}
	t, ok := engagement.ParseStamp(first(o, "as-of"))
	if !ok {
		return t, errUsage
	}
	return t, nil
}

// writeNew creates an owner-only file and never replaces one.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("could not create the output; choose a new file")
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("could not finish the output; discard any partial file")
	}
	return nil
}

func readFile(path, what string, limit int64) ([]byte, error) {
	data, err := readInput(path, limit)
	if err != nil {
		return nil, fmt.Errorf("could not read the %s; expected a regular local file within the size limit", what)
	}
	return data, nil
}

func readSigned(path string) (engagement.Envelope, error) {
	data, err := readFile(path, "signed statement", 2*engagement.MaxInputBytes)
	if err != nil {
		return engagement.Envelope{}, err
	}
	return engagement.ParseEnvelope(data)
}

func finish(err error, usage string, out io.Writer) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintln(out, usage)
		return 2
	}
	fmt.Fprintf(out, "Refused: %s.\n", err)
	return 1
}

func runEngagementRecord(args []string, out io.Writer) int {
	rest := args[1:]
	switch args[0] {
	case "findings":
		return runFindings(rest, out)
	case "status":
		return engagementStatus(rest, out)
	case "starter":
		if len(rest) != 0 {
			return finish(errUsage, engagementUsage, out)
		}
		out.Write(engagement.Starter)
		return 0
	}
	commands := map[string]func([]string, io.Writer) error{
		"init": engagementTerms(false), "amend": engagementTerms(true),
		"prepare": engagementPrepare, "sign": engagementSign, "apply": engagementApply,
		"history": engagementHistory, "brief": engagementBrief, "demo": engagementDemo,
	}
	command := commands[args[0]]
	if command == nil {
		return finish(errUsage, engagementUsage, out)
	}
	return finish(command(rest, out), engagementUsage, out)
}

func engagementTerms(amend bool) func([]string, io.Writer) error {
	return func(args []string, out io.Writer) error {
		o, err := options(args, "record dir")
		if err != nil {
			return err
		}
		data, err := readFile(first(o, "record"), "record", engagement.MaxInputBytes)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		record, err := engagement.ParseRecord(data, now)
		if err != nil {
			return err
		}
		if !amend {
			if err := engagement.Init(first(o, "dir"), record, now); err != nil {
				return err
			}
			fmt.Fprintf(out, "Recorded %s in a new private workspace.\n", record.ID)
			fmt.Fprintln(out, "Next: a signed approval to contact the provider, then a separate signed consent to test.")
			return nil
		}
		w, err := engagement.OpenWorkspace(first(o, "dir"))
		if err != nil {
			return err
		}
		defer w.Close()
		if err := w.Amend(record, now); err != nil {
			return err
		}
		fmt.Fprintf(out, "Recorded amended terms for %s. Testing needs a new signed consent.\n", record.ID)
		return nil
	}
}

func engagementPrepare(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	spec := "dir reason out expires"
	switch args[0] {
	case "contact", "consent":
	case "revocation":
		spec = "dir reason out"
	default:
		return errUsage
	}
	o, err := options(args[1:], spec)
	if err != nil {
		return err
	}
	w, err := engagement.OpenWorkspace(first(o, "dir"))
	if err != nil {
		return err
	}
	defer w.Close()
	state, err := w.Load()
	if err != nil {
		return err
	}
	payload, err := state.Prepare(args[0], first(o, "reason"), first(o, "expires"), time.Now().UTC())
	if err != nil {
		return err
	}
	if err := writeNew(first(o, "out"), payload); err != nil {
		return err
	}
	fmt.Fprintf(out, "Wrote an unsigned %s statement. It has no effect until the owner signs it and it is applied.\n", args[0])
	return nil
}

// engagementSign previews by default and signs only with -confirm.
func engagementSign(args []string, out io.Writer) error {
	o, err := options(args, "in key out !confirm")
	if err != nil {
		return err
	}
	payload, err := readFile(first(o, "in"), "statement", engagement.MaxInputBytes)
	if err != nil {
		return err
	}
	var kind struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(payload, &kind) != nil {
		return errors.New("the statement is not JSON")
	}
	if strings.HasPrefix(kind.Type, "ina.findings.") {
		err = extfindings.CheckStatement(kind.Type, payload)
	} else {
		_, err = engagement.ParseStatement(payload)
	}
	if err != nil {
		return err
	}
	var preview bytes.Buffer
	if json.Indent(&preview, payload, "", "  ") != nil {
		return errors.New("the statement is not JSON")
	}
	fmt.Fprintf(out, "%s\n\n", preview.String())
	if first(o, "confirm") == "" {
		fmt.Fprintln(out, "Preview only. Nothing was signed. Read the statement, then repeat with -confirm.")
		return nil
	}
	info, err := os.Lstat(first(o, "key"))
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		return errors.New("the signing key must be a file readable by its owner only (chmod 600)")
	}
	data, err := readFile(first(o, "key"), "signing key", 4096)
	if err != nil {
		return err
	}
	key, err := engagement.ParsePrivateKey(data)
	if err != nil {
		return err
	}
	signed, err := json.Marshal(engagement.Seal(key, payload))
	if err != nil {
		return errors.New("could not encode the signed statement")
	}
	if err := writeNew(first(o, "out"), append(signed, '\n')); err != nil {
		return err
	}
	fmt.Fprintln(out, "Signed locally. Nothing was sent.")
	return nil
}

func engagementApply(args []string, out io.Writer) error {
	o, err := options(args, "in dir")
	if err != nil {
		return err
	}
	signed, err := readSigned(first(o, "in"))
	if err != nil {
		return err
	}
	w, err := engagement.OpenWorkspace(first(o, "dir"))
	if err != nil {
		return err
	}
	defer w.Close()
	kind, err := w.Apply(signed, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Verified and recorded the owner's signed %s statement. Ina contacted nobody and started no test.\n", kind)
	return nil
}

func engagementStatus(args []string, out io.Writer) int {
	allowed := false
	err := func() error {
		o, err := options(args, "dir ?as-of")
		if err != nil {
			return err
		}
		now, err := asOf(o)
		if err != nil {
			return err
		}
		w, err := engagement.OpenWorkspace(first(o, "dir"))
		if err != nil {
			return err
		}
		defer w.Close()
		s, err := extfindings.Load(w)
		if err != nil {
			return err
		}
		if err := s.CheckTime(now); err != nil {
			return err
		}
		contact, contactWhy := s.Auth.Contact(now)
		testing, testingWhy := s.Auth.Testing(now)
		allowed = testing
		word := map[bool]string{true: "yes", false: "no"}
		fmt.Fprintf(out, "%s as of %s\n", s.Auth.Record.ID, engagement.Stamp(now))
		fmt.Fprintf(out, "Contact with the provider approved: %s (%s)\n", word[contact], contactWhy)
		fmt.Fprintf(out, "Testing authorized: %s (%s)\n", word[testing], testingWhy)
		fmt.Fprintf(out, "Owner key %s | provider key %s\n",
			engagement.KeyFingerprint(s.Auth.Record.Owner.PublicKey),
			engagement.KeyFingerprint(s.Auth.Record.Provider.PublicKey))
		fmt.Fprintf(out, "Authorization history: %d entries, head %s\n", len(s.Auth.Entries), s.Auth.Head())
		fmt.Fprintf(out, "Findings history: %d entries, head %s\n", s.Len(), s.Head())
		fmt.Fprintln(out, "Ina checked signatures, dates and terms. It cannot confirm who holds a key.")
		return nil
	}()
	if err == nil && !allowed {
		return 3
	}
	return finish(err, engagementUsage, out)
}

func engagementHistory(args []string, out io.Writer) error {
	o, err := options(args, "dir")
	if err != nil {
		return err
	}
	w, err := engagement.OpenWorkspace(first(o, "dir"))
	if err != nil {
		return err
	}
	defer w.Close()
	s, err := w.Load()
	if err != nil {
		return err
	}
	for i, e := range s.Entries {
		note := "unsigned terms"
		if e.Kind != "record" {
			note = "signed by the owner"
		} else if i > 0 {
			note = "unsigned amendment, ends any consent"
		}
		fmt.Fprintf(out, "%d  %s  %-10s  %s  (%s)\n", e.Seq, e.At, e.Kind, s.Heads[i][:16], note)
	}
	fmt.Fprintf(out, "Chain and signatures verified. Head %s\n", s.Head())
	fmt.Fprintln(out, "Keep the head elsewhere. A local chain cannot show that its newest entries were removed.")
	return nil
}

func engagementBrief(args []string, out io.Writer) error {
	o, err := options(args, "dir out")
	if err != nil {
		return err
	}
	w, err := engagement.OpenWorkspace(first(o, "dir"))
	if err != nil {
		return err
	}
	defer w.Close()
	s, err := w.Load()
	if err != nil {
		return err
	}
	text, err := s.Brief(time.Now().UTC())
	if err != nil {
		return err
	}
	if err := writeNew(first(o, "out"), []byte(text)); err != nil {
		return err
	}
	fmt.Fprintln(out, "Wrote the private provider brief locally. Nothing was sent.")
	return nil
}

func engagementDemo(args []string, out io.Writer) error {
	o, err := options(args, "dir")
	if err != nil {
		return err
	}
	s, err := extfindings.Demo(first(o, "dir"))
	if err != nil {
		return err
	}
	fmt.Fprint(out, s.List(extfindings.DemoTime))
	fmt.Fprintln(out, "\nWrote a synthetic workspace with provider-brief.md, disclosure.md and buyer-summary.md.")
	fmt.Fprintln(out, "All parties, keys and results are fictional. No test ran and nothing was sent.")
	return nil
}
