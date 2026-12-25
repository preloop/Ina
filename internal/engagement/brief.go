package engagement

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Brief renders the private scope note for the provider. It needs a contact
// approval in force, because preparing it is the step before contact.
func (s *State) Brief(now time.Time) (string, error) {
	if ok, _ := s.Contact(now); !ok {
		return "", errors.New("no approval to contact the provider is in force")
	}
	r := s.Record
	testing, reason := s.Testing(now)
	permission := "**No testing is authorized at this time:** " + Escape(reason) + "."
	if testing {
		permission = "Testing is authorized within the windows below: " + Escape(reason) + "."
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# Private engagement brief %s

**Prepared by the owner · Not a consent · Confidential**

As of %s. %s
Only the owner's signed consent authorizes testing. Compare its key
fingerprint, %s, over a second channel. Ina ran no test and sent nothing.

- Owner: %s, represented by the %s
- Provider: %s, reviewer role %s
- Service: %s
- Test window: %s through %s (UTC days)
`, r.ID, Stamp(now), permission, KeyFingerprint(r.Owner.PublicKey),
		Escape(r.Owner.Organization), Escape(r.Owner.Signatory),
		Escape(r.Provider.Organization), Escape(r.Provider.Reviewer),
		Escape(r.Service), r.Window.Start, r.Window.End)
	if r.RetestWindow != nil {
		fmt.Fprintf(&b, "- Retest window: %s through %s\n", r.RetestWindow.Start, r.RetestWindow.End)
	} else {
		b.WriteString("- Retest window: none agreed\n")
	}
	b.WriteString("\n## Scope\n\n| Target | Kind | Name | Environment | Third-party permission |\n| --- | --- | --- | --- | --- |\n")
	for _, t := range r.Scope {
		permission := "Not needed, owner hosted"
		if t.Hosting == "third_party" {
			permission = Escape(t.PermissionReference)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", t.ID, Escape(t.Kind),
			Escape(t.Target), Escape(t.Environment), permission)
	}
	list := func(title string, items []string) {
		fmt.Fprintf(&b, "\n## %s\n\n", title)
		for _, item := range items {
			fmt.Fprintf(&b, "- %s\n", Escape(item))
		}
	}
	list("Out of scope", append([]string{"Anything not listed under scope"}, r.Exclusions...))
	if len(r.Restrictions) > 0 {
		list("Restrictions", r.Restrictions)
	}
	b.WriteString("\n## Emergency contacts\n\n| Party | Role | Channel | Hours |\n| --- | --- | --- | --- |\n")
	for _, c := range r.EmergencyContacts {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.Party, Escape(c.Role), Escape(c.Channel), Escape(c.Hours))
	}
	fmt.Fprintf(&b, `
Stop at once if either party reports an incident or the owner revokes consent.

## Handling and return

- Confidentiality terms: %s
- Delete or return working copies by %s, subject to recorded legal holds.
- Sign each delivery and each retest decision with the reviewer key whose
  fingerprint is %s.
- Refer to evidence by label and SHA-256. Send no secrets or customer data.
`, Escape(r.Handling.ConfidentialityReference), r.Handling.DeleteBy, KeyFingerprint(r.Provider.PublicKey))
	return b.String(), nil
}
