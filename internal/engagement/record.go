package engagement

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MaxInputBytes bounds a record or statement file.
const MaxInputBytes = 1 << 20

// maxWindow bounds a single test window.
const maxWindow = 90 * 24 * time.Hour

// Starter is a synthetic record to edit. It omits both public keys, so it
// cannot be used until real ones are filled in.
//
//go:embed starter.json
var Starter []byte

// Record describes one engagement with an outside provider. It holds what the
// owner declares. Ina checks that it is complete and consistent and cannot
// check that it is true.
type Record struct {
	Version           int        `json:"version"`
	ID                string     `json:"id"`
	Service           string     `json:"service"`
	Owner             Owner      `json:"owner"`
	Provider          Provider   `json:"provider"`
	Scope             []Target   `json:"scope"`
	Exclusions        []string   `json:"exclusions"`
	Restrictions      []string   `json:"restrictions"`
	Window            Window     `json:"window"`
	RetestWindow      *Window    `json:"retest_window,omitempty"`
	EmergencyContacts []Contact  `json:"emergency_contacts"`
	LegalReview       Review     `json:"legal_review"`
	Oversight         Review     `json:"oversight"`
	Handling          Handling   `json:"handling"`
	BuyerWording      BuyerWords `json:"buyer_wording"`
}

// Owner is the rights holder. Its key signs every approval.
type Owner struct {
	Organization string       `json:"organization"`
	Signatory    string       `json:"signatory"`
	PublicKey    string       `json:"public_key"`
	Verification Verification `json:"verification"`
}

// Verification records how the owner's identity and rights were established.
type Verification struct {
	Method            string `json:"method"`
	IdentityReference string `json:"identity_reference"`
	RightsReference   string `json:"rights_reference"`
	VerifiedBy        string `json:"verified_by"`
	VerifiedOn        string `json:"verified_on"`
}

// Provider is the outside tester. Its key signs deliveries and decisions.
type Provider struct {
	Organization     string       `json:"organization"`
	Reviewer         string       `json:"reviewer"`
	PublicKey        string       `json:"public_key"`
	Qualification    Review       `json:"qualification"`
	Independence     Independence `json:"independence"`
	NamingPermission string       `json:"naming_permission"`
}

// Independence records the conflict check. CommonOwnership must be stated.
type Independence struct {
	CommonOwnership *bool  `json:"common_ownership"`
	Conflicts       string `json:"conflicts"`
	Reference       string `json:"reference"`
	AssessedOn      string `json:"assessed_on"`
}

// Target is one item the provider may test.
type Target struct {
	ID                  string `json:"id"`
	Kind                string `json:"kind"`
	Target              string `json:"target"`
	Environment         string `json:"environment"`
	Hosting             string `json:"hosting"`
	PermissionReference string `json:"permission_reference"`
}

// Window is an inclusive range of UTC calendar days.
type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Contact is reachable during testing.
type Contact struct {
	Party   string `json:"party"`
	Role    string `json:"role"`
	Channel string `json:"channel"`
	Hours   string `json:"hours"`
}

// Review is a dated check by a named role.
type Review struct {
	By        string `json:"by"`
	On        string `json:"on"`
	Reference string `json:"reference"`
}

// Handling records confidentiality terms and the disposal deadline.
type Handling struct {
	ConfidentialityReference string `json:"confidentiality_reference"`
	DeleteBy                 string `json:"delete_by"`
}

// BuyerWords is the only record text that can enter a buyer document.
type BuyerWords struct {
	Scope      string `json:"scope"`
	Exclusions string `json:"exclusions"`
}

var (
	engagementID = regexp.MustCompile(`^ENG-[A-Z0-9][A-Z0-9-]{0,39}$`)
	targetID     = regexp.MustCompile(`^T-[0-9]{1,4}$`)
)

// ParseRecord decodes and validates a record at the given time.
func ParseRecord(data []byte, now time.Time) (*Record, error) {
	var r Record
	if err := DecodeFile(data, &r); err != nil {
		return nil, err
	}
	if err := r.validate(now); err != nil {
		return nil, err
	}
	return &r, nil
}

func (r *Record) validate(now time.Time) error {
	v := &Validator{}
	today := now.UTC().Format(dateForm)
	if r.Version != 1 {
		v.Fail("version", "must be 1")
	}
	if !engagementID.MatchString(r.ID) {
		v.Fail("id", "must look like ENG-2026-001")
	}
	v.Label("service", r.Service, true)

	v.Label("owner.organization", r.Owner.Organization, true)
	v.Label("owner.signatory", r.Owner.Signatory, true)
	ownerKey := v.key("owner.public_key", r.Owner.PublicKey)
	c := r.Owner.Verification
	switch c.Method {
	case "registry_and_callback", "signed_contract", "in_person":
	default:
		v.Fail("owner.verification.method", "must be registry_and_callback, signed_contract or in_person; control of a DNS name is not enough")
	}
	v.Label("owner.verification.identity_reference", c.IdentityReference, true)
	v.Label("owner.verification.rights_reference", c.RightsReference, true)
	v.past("owner.verification", Review{c.VerifiedBy, c.VerifiedOn, c.IdentityReference}, today)
	if same(c.VerifiedBy, r.Owner.Signatory) {
		v.Fail("owner.verification.verified_by", "must differ from the signatory")
	}

	v.Label("provider.organization", r.Provider.Organization, true)
	v.Label("provider.reviewer", r.Provider.Reviewer, true)
	v.Label("provider.naming_permission", r.Provider.NamingPermission, false)
	providerKey := v.key("provider.public_key", r.Provider.PublicKey)
	if same(r.Provider.Organization, r.Owner.Organization) {
		v.Fail("provider.organization", "must differ from the owner; a first party cannot be the independent provider")
	}
	if ownerKey != "" && ownerKey == providerKey {
		v.Fail("provider.public_key", "must differ from the owner's key")
	}
	v.past("provider.qualification", r.Provider.Qualification, today)
	in := r.Provider.Independence
	if in.CommonOwnership == nil {
		v.Fail("provider.independence.common_ownership", "must be stated")
	} else if *in.CommonOwnership {
		v.Fail("provider.independence.common_ownership", "a provider under common ownership is not independent")
	}
	v.Label("provider.independence.conflicts", in.Conflicts, true)
	v.past("provider.independence", Review{r.Provider.Reviewer, in.AssessedOn, in.Reference}, today)

	v.Count("scope", len(r.Scope), 1)
	ids, names := map[string]bool{}, map[string]bool{}
	for i, t := range r.Scope {
		p := fmt.Sprintf("scope[%d].", i)
		if !targetID.MatchString(t.ID) || ids[t.ID] {
			v.Fail(p+"id", "must be unique and look like T-1")
		}
		ids[t.ID] = true
		v.Label(p+"kind", t.Kind, true)
		v.Label(p+"target", t.Target, true)
		if strings.Contains(t.Target, "*") {
			v.Fail(p+"target", "must name one target; wildcards are not explicit scope")
		}
		names[strings.ToLower(t.Target)] = true
		v.Label(p+"environment", t.Environment, true)
		v.Label(p+"permission_reference", t.PermissionReference, t.Hosting == "third_party")
		if t.Hosting != "owner" && t.Hosting != "third_party" {
			v.Fail(p+"hosting", "must be owner or third_party")
		}
	}
	v.Count("exclusions", len(r.Exclusions), 1)
	for i, s := range r.Exclusions {
		p := fmt.Sprintf("exclusions[%d]", i)
		v.Label(p, s, true)
		if names[strings.ToLower(s)] {
			v.Fail(p, "is also listed in scope")
		}
	}
	v.Count("restrictions", len(r.Restrictions), 0)
	for i, s := range r.Restrictions {
		v.Label(fmt.Sprintf("restrictions[%d]", i), s, true)
	}

	v.window("window", r.Window)
	last := r.Window.End
	if r.RetestWindow != nil {
		v.window("retest_window", *r.RetestWindow)
		if r.RetestWindow.Start <= r.Window.End {
			v.Fail("retest_window.start", "must be after the test window")
		}
		last = r.RetestWindow.End
	}
	if last < today {
		v.Fail("window", "has expired; the last authorized day is in the past")
	}

	v.Count("emergency_contacts", len(r.EmergencyContacts), 1)
	parties := map[string]bool{}
	for i, c := range r.EmergencyContacts {
		p := fmt.Sprintf("emergency_contacts[%d].", i)
		if c.Party != "owner" && c.Party != "provider" {
			v.Fail(p+"party", "must be owner or provider")
		}
		parties[c.Party] = true
		v.Label(p+"role", c.Role, true)
		v.Label(p+"channel", c.Channel, true)
		v.Label(p+"hours", c.Hours, true)
	}
	if !parties["owner"] || !parties["provider"] {
		v.Fail("emergency_contacts", "needs one contact for the owner and one for the provider")
	}
	v.past("legal_review", r.LegalReview, today)
	v.past("oversight", r.Oversight, today)
	v.Label("handling.confidentiality_reference", r.Handling.ConfidentialityReference, true)
	v.Date("handling.delete_by", r.Handling.DeleteBy)
	if r.Handling.DeleteBy <= last {
		v.Fail("handling.delete_by", "must be after the last authorized day")
	}
	v.Label("buyer_wording.scope", r.BuyerWording.Scope, true)
	v.Label("buyer_wording.exclusions", r.BuyerWording.Exclusions, true)
	return v.Err
}

func same(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func (v *Validator) key(field, s string) string {
	key := DecodeKey(s)
	if key == nil {
		v.Fail(field, "must be the base64 line from an Ed25519 PUBLIC KEY PEM file")
	}
	return string(key)
}

func (v *Validator) past(field string, r Review, today string) {
	v.Label(field+".by", r.By, true)
	v.Label(field+".reference", r.Reference, true)
	v.Date(field+" date", r.On)
	if r.On > today {
		v.Fail(field+" date", "is in the future")
	}
}

func (v *Validator) window(field string, w Window) {
	v.Date(field+".start", w.Start)
	v.Date(field+".end", w.End)
	if v.Err != nil {
		return
	}
	start, _ := time.Parse(dateForm, w.Start)
	if w.End < w.Start {
		v.Fail(field+".end", "is before the start")
	} else if !w.after().Before(start.Add(maxWindow + 1)) {
		v.Fail(field, "is longer than 90 days")
	}
}

// after is the first instant past the window's last day.
func (w Window) after() time.Time {
	end, _ := time.Parse(dateForm, w.End)
	return end.AddDate(0, 0, 1)
}

func (w Window) contains(from, to string) bool { return w.Start <= from && to <= w.End }

func (r *Record) windows() []Window {
	if r.RetestWindow == nil {
		return []Window{r.Window}
	}
	return []Window{r.Window, *r.RetestWindow}
}

// closes is when no further testing is possible under the record.
func (r *Record) closes() time.Time {
	all := r.windows()
	return all[len(all)-1].after()
}

func (r *Record) inScope(id string) bool {
	return slices.ContainsFunc(r.Scope, func(t Target) bool { return t.ID == id })
}
