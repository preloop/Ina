package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"ina.sh/ina/internal/engagement"
	"ina.sh/ina/internal/extfindings"
)

const findingsUsage = `Track an outside provider's signed findings (private, local files only)
Provider side:
  ina engagement findings delivery -meta FILE -report FILE -out FILE
Workspace:
  ina engagement findings import -dir DIR -in SIGNED -report FILE
  ina engagement findings list -dir DIR [-as-of TIME]
  ina engagement findings assign -dir DIR -finding ID -owner ROLE [-due DATE]
  ina engagement findings dispute -dir DIR -finding ID -reason TEXT
  ina engagement findings retest -dir DIR -finding ID -date DATE
  ina engagement findings decision -dir DIR -finding ID -reason TEXT -out FILE
      -outcome closed|still_open -retested DATE -evidence LABEL=SHA256 ...
      -outcome dispute_upheld|withdrawn
  ina engagement findings apply -dir DIR -in SIGNED
Documents:
  ina engagement findings disclosure -dir DIR -out FILE [-as-of TIME]
  ina engagement findings buyer -dir DIR -out FILE [-as-of TIME]

Deliveries and decisions are signed with: ina engagement sign
Only the reviewer's signed decision can close a finding.`

func runFindings(args []string, out io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, findingsUsage)
		return 0
	}
	if len(args) == 0 {
		return finish(errUsage, findingsUsage, out)
	}
	return finish(findings(args[0], args[1:], out), findingsUsage, out)
}

func findings(command string, args []string, out io.Writer) error {
	specs := map[string]string{
		"delivery":   "meta report out",
		"import":     "dir in report",
		"list":       "dir ?as-of",
		"assign":     "dir finding owner ?due",
		"dispute":    "dir finding reason",
		"retest":     "dir finding date",
		"decision":   "dir finding outcome reason out ?retested *evidence",
		"apply":      "dir in",
		"disclosure": "dir out ?as-of",
		"buyer":      "dir out ?as-of",
	}
	spec, known := specs[command]
	if !known {
		return errUsage
	}
	o, err := options(args, spec)
	if err != nil {
		return err
	}
	now, err := asOf(o)
	if err != nil {
		return err
	}
	if command == "delivery" {
		return findingsDelivery(o, now, out)
	}
	w, err := engagement.OpenWorkspace(first(o, "dir"))
	if err != nil {
		return err
	}
	defer w.Close()
	id := first(o, "finding")
	switch command {
	case "import":
		signed, err := readSigned(first(o, "in"))
		if err != nil {
			return err
		}
		report, err := readFile(first(o, "report"), "report", extfindings.MaxReportBytes)
		if err != nil {
			return err
		}
		got, err := extfindings.Import(w, signed, report, now)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Imported %d finding(s) from signed delivery %s into the private workspace.\n", got.Findings, got.ID)
		for _, note := range got.Notes {
			fmt.Fprintln(out, "Note:", note)
		}
		return nil
	case "assign":
		err = extfindings.Assign(w, id, first(o, "owner"), first(o, "due"), now)
	case "dispute":
		err = extfindings.Dispute(w, id, first(o, "reason"), now)
	case "retest":
		err = extfindings.Schedule(w, id, first(o, "date"), now)
	case "apply":
		signed, readErr := readSigned(first(o, "in"))
		if readErr != nil {
			return readErr
		}
		err = extfindings.Decide(w, signed, now)
	default:
		return findingsDocument(command, w, o, now, out)
	}
	if err == nil {
		fmt.Fprintln(out, "Recorded in the private findings history. Nothing was sent.")
	}
	return err
}

func findingsDelivery(o map[string][]string, now time.Time, out io.Writer) error {
	meta, err := readFile(first(o, "meta"), "delivery description", engagement.MaxInputBytes)
	if err != nil {
		return err
	}
	report, err := readFile(first(o, "report"), "report", extfindings.MaxReportBytes)
	if err != nil {
		return err
	}
	payload, err := extfindings.PrepareDelivery(meta, report, now)
	if err != nil {
		return err
	}
	if err := writeNew(first(o, "out"), payload); err != nil {
		return err
	}
	fmt.Fprintln(out, "Wrote an unsigned delivery statement for the reviewer to sign.")
	return nil
}

func findingsDocument(command string, w *engagement.Workspace, o map[string][]string, now time.Time, out io.Writer) error {
	s, err := extfindings.Load(w)
	if err != nil {
		return err
	}
	if err := s.CheckTime(now); err != nil {
		return err
	}
	var data []byte
	var what string
	switch command {
	case "list":
		_, err := io.WriteString(out, s.List(now))
		return err
	case "decision":
		var evidence []extfindings.Evidence
		for _, item := range o["evidence"] {
			at := strings.LastIndex(item, "=")
			if at < 0 {
				return errUsage
			}
			evidence = append(evidence, extfindings.Evidence{Label: item[:at], SHA256: item[at+1:]})
		}
		data, err = s.PrepareDecision(first(o, "finding"), first(o, "outcome"), first(o, "retested"), first(o, "reason"), evidence, now)
		what = "an unsigned decision. It has no effect until the provider's reviewer signs it and it is applied"
	default:
		render := s.Disclosure
		what = "a redacted disclosure draft. Review and approve it before sharing"
		if command == "buyer" {
			render, what = s.BuyerSummary, "a buyer summary draft. Review and approve it before sharing"
		}
		var text string
		text, err = render(now, false)
		data = []byte(text)
	}
	if err != nil {
		return err
	}
	if err := writeNew(first(o, "out"), data); err != nil {
		return err
	}
	fmt.Fprintf(out, "Wrote %s. Nothing was sent.\n", what)
	return nil
}
