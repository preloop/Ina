package engagement

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ina.sh/ina/internal/privacy"
)

const (
	dateForm = "2006-01-02"
	maxLabel = 400
	maxProse = 4000
	maxItems = 200
)

// Validator keeps the first problem found. Messages name a field and never
// repeat its value, because values are private and may be hostile.
type Validator struct{ Err error }

// Fail records a problem unless an earlier one was found.
func (v *Validator) Fail(field, problem string) {
	if v.Err == nil {
		v.Err = fmt.Errorf("%s: %s", field, problem)
	}
}

// Label checks one line of text.
func (v *Validator) Label(field, s string, required bool) { v.text(field, s, required, false) }

// Prose checks longer text that may contain line breaks.
func (v *Validator) Prose(field, s string, required bool) { v.text(field, s, required, true) }

func (v *Validator) text(field, s string, required, prose bool) {
	limit := maxLabel
	if prose {
		limit = maxProse
	}
	switch {
	case s == "" && required:
		v.Fail(field, "is required")
	case strings.TrimSpace(s) != s:
		v.Fail(field, "starts or ends with a space")
	case len(s) > limit:
		v.Fail(field, fmt.Sprintf("is longer than %d bytes", limit))
	case !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return Unprintable(r) && !(prose && r == '\n')
	}):
		v.Fail(field, "contains control characters or invalid text")
	case CredentialLike(s):
		v.Fail(field, "looks like it contains a credential; refer to it by a label")
	}
}

// Date checks a calendar date.
func (v *Validator) Date(field, s string) {
	if !validDate(s) {
		v.Fail(field, "is required as a calendar date in YYYY-MM-DD form")
	}
}

// Count bounds a list.
func (v *Validator) Count(field string, n, least int) {
	if n < least {
		v.Fail(field, "needs at least one entry")
	}
	if n > maxItems {
		v.Fail(field, fmt.Sprintf("has more than %d entries", maxItems))
	}
}

func validDate(s string) bool {
	t, err := time.Parse(dateForm, s)
	return err == nil && t.Format(dateForm) == s
}

// Unprintable reports control, line separator and invisible format characters,
// including bidirectional overrides.
func Unprintable(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

var addressing = regexp.MustCompile(`(?i)https?:|www\.|@`)

// CredentialLike screens for credential formats. Unlike the public sharing
// screen it accepts links and addresses, which private records need.
func CredentialLike(s string) bool {
	return privacy.Sensitive(addressing.ReplaceAllString(s, " "))
}

var markdown = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", `\<`, ">", `\>`, "|", `\|`, "#", `\#`, "&", `\&`, "!", `\!`,
	"~", `\~`, "\n", " ",
)

// Escape keeps record text from being read as Markdown or HTML.
func Escape(s string) string { return markdown.Replace(s) }

// Stamp formats a UTC timestamp in the one form signed statements use.
func Stamp(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

// ParseStamp accepts only the form Stamp writes.
func ParseStamp(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil && Stamp(t) == s
}

// DecodeFile strictly decodes a hand-written JSON object. Go folds the case of
// field names and lets later duplicates win, so both are refused here.
func DecodeFile(data []byte, target any) error {
	if !utf8.Valid(data) || !uniqueKeys(json.NewDecoder(bytes.NewReader(data)), 0) {
		return errors.New("input is not valid JSON or repeats a field")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return errors.New("input does not match the documented fields (see docs/engagements.md)")
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("input has content after the JSON object")
	}
	return nil
}

// decodeCanonical accepts only the exact bytes json.Marshal would write, so a
// signed or chained document has a single reading.
func decodeCanonical(data []byte, target any) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil {
		return false
	}
	again, err := json.Marshal(target)
	return err == nil && bytes.Equal(again, data)
}

func uniqueKeys(dec *json.Decoder, depth int) bool {
	token, err := dec.Token()
	if err != nil || depth > 32 {
		return false
	}
	open, ok := token.(json.Delim)
	if !ok {
		return true
	}
	seen := map[string]bool{}
	for dec.More() {
		if open == '{' {
			key, err := dec.Token()
			name, _ := key.(string)
			// Both steps are needed: Go also folds U+017F and U+212A to ASCII.
			name = strings.ToUpper(strings.ToLower(name))
			if err != nil || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !uniqueKeys(dec, depth+1) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}
