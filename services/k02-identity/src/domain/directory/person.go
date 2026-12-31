// Package directory holds the rules for the people of an installation: which pseudonym stands for a
// person of the customer's IDM, to which areas they belong, and what follows when the IDM says that
// something has changed (K02 LLD 3 and 6). It knows neither the database nor other components.
package directory

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The limits of what an IDM can say about a person.
const (
	// maxSubject is the limit of OpenID Connect Core 2 for sub.
	maxSubject = 255
	maxGroup   = 256
	maxGroups  = 2000
	maxName    = 1024
)

var (
	// ErrUnusable is wrapped by the reason why something the IDM says cannot be used.
	ErrUnusable = errors.New("what the IDM says cannot be used")
	// ErrUnknown says that the directory has no such person.
	ErrUnknown = errors.New("no such person")
	// ErrKnown says that the IDM has created somebody whom it had created already.
	ErrKnown = errors.New("the person is known already")
	// ErrInactive says that a person may not use the platform, whatever a sign-in at the IDM says.
	ErrInactive = errors.New("the person is suspended or has left")
	// ErrNotAllowed says that somebody is in none of the groups that let people in with a sign-in.
	ErrNotAllowed = errors.New("the person is in no allowed group")
	// ErrNoArea says that the groups of a person lead to no area.
	ErrNoArea = errors.New("the person belongs to no area")
	// ErrMeanwhile says that somebody else changed the same person at the same time.
	ErrMeanwhile = errors.New("the person was changed meanwhile")
	// ErrNamesHalted says that names can be neither sealed nor opened, because somebody has halted their key
	// in K14. What takes the platform from a person does not wait for the end of that (K02 LLD 8).
	ErrNamesHalted = errors.New("the key of the names is halted")
)

// State says whether a person may use the platform.
type State string

// The states of K02 LLD 3.2.
const (
	Active        State = "active"
	Suspended     State = "suspended"
	Deprovisioned State = "deprovisioned"
	Erased        State = "erased"
)

// Source is the way on which the directory learns something about a person.
type Source string

// The sources of K02 LLD 6.
const (
	SCIM      Source = "scim"
	SignIn    Source = "jit"
	Reconcile Source = "reconcile"
	// Request is what a person has asked for over K17. It changes who keeps the person current for nobody.
	Request Source = "k17"
)

// Subject identifies a person at an IDM. The ID never changes there and is never given to somebody
// else; a name or an e-mail address is no subject (K02 LLD 3.1).
type Subject struct{ Issuer, ID string }

// Names is what the IDM calls a person. Nothing else in the directory tells who somebody is.
type Names struct {
	Display string `json:"display,omitzero"`
	User    string `json:"user,omitzero"`
	Email   string `json:"email,omitzero"`
}

// SealedNames are the names of one person under a data key that is only for this person. Index finds
// the person by their user name, and Fingerprint shows whether the names are still the same; neither
// says anything else about them.
type SealedNames struct {
	Key                               wire.KeyRef
	Wrapped, Data, Index, Fingerprint []byte
}

// Person is what the directory knows about a person.
type Person struct {
	Pseudonym wire.Pseudonym
	Subject   Subject
	State     State
	// Source says who has brought the person: SignIn until SCIM or a listing takes over.
	Source Source
	Areas  []wire.Area
	// Groups are the IDM's immutable identifiers, in their order.
	Groups []string
	Names  *SealedNames
	// Manager is the person's manager at the same IDM (ADR-0026), or empty.
	Manager wire.Pseudonym
	// RevokedBefore makes tokens invalid that go back to an earlier sign-in; zero means none.
	RevokedBefore time.Time
	// Version counts the changes; AsOf is the time of the database at which all this was true.
	Version          int64
	Created, Updated time.Time
	AsOf             time.Time
}

// Left reports whether the person is not at the IDM any more.
func (p *Person) Left() bool {
	return p.State == Deprovisioned || p.State == Erased
}

// Observation is what an IDM says about a person at one moment.
type Observation struct {
	Subject Subject
	Source  Source
	Active  bool
	Names   Names
	// Groups are the immutable identifiers of all groups the person is in, nested ones included.
	Groups []string
}

// check returns why a subject cannot be used.
func (s Subject) check() error {
	if s.Issuer == "" || !usable(s.ID, maxSubject) {
		return fmt.Errorf("subject: %w", ErrUnusable)
	}
	return nil
}

// check returns why names cannot be used.
func (n Names) check() error {
	for _, name := range []string{n.Display, n.User, n.Email} {
		if len(name) > maxName || !utf8.ValidString(name) {
			return fmt.Errorf("name: %w", ErrUnusable)
		}
	}
	return nil
}

// check returns why an observation cannot be used. The text names the part and never its value.
func (o Observation) check() error {
	if err := o.Subject.check(); err != nil {
		return err
	}
	if len(o.Groups) > maxGroups {
		return fmt.Errorf("%d groups: %w", len(o.Groups), ErrUnusable)
	}
	for _, group := range o.Groups {
		if !usable(group, maxGroup) {
			return fmt.Errorf("identifier of a group: %w", ErrUnusable)
		}
	}
	return o.Names.check()
}

// usable reports whether a text can be an identifier.
func usable(text string, limit int) bool {
	return text != "" && len(text) <= limit && utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl)
}

// crockford is Crockford's base32 in lower case, which leaves out letters that look like digits.
var crockford = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// NewPseudonym returns the name of somebody new outside of K02, with the letters of their kind: p for a
// person, a for an agent. It is random and not derived from anything the IDM knows, so that nobody can
// compute whom it stands for (K02 LLD 3.1).
func NewPseudonym(kind string) wire.Pseudonym {
	value := make([]byte, 16)
	_, _ = rand.Read(value) // never fails (crypto/rand)
	return wire.Pseudonym(kind + "-" + crockford.EncodeToString(value))
}
