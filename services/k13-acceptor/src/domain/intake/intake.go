// Package intake decides whether K13 takes an entry (K13 LLD 2.1 and 2.2): its type and fields are in
// the catalogue, the component may write the type, and whoever is named stands behind the call.
package intake

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// ownPurpose is that of entries which the chain writes about itself.
const ownPurpose = "system.checkpoint"

var (
	// ErrField is wrapped by every reason why an entry does not match its event type.
	ErrField = errors.New("the entry does not match its event type")
	// ErrDenied is wrapped when a component may not write what it sent.
	ErrDenied = errors.New("the component may not write this entry")
)

// Caller is who writes, in which context.
type Caller struct {
	// Name is the one in the certificate.
	Name    identity.Name
	Purpose string
	Run     wire.ID
	// Signed says that a verified access token came with the call; area, principal and actor are from it.
	Signed           bool
	Area             wire.Area
	Principal, Actor wire.Pseudonym
}

// Submission is an entry as a component sends it.
type Submission struct {
	// Key makes a repeat harmless (Idempotency-Key).
	Key       string         `json:"-"`
	Type      string         `json:"type"`
	Version   int            `json:"version"`
	Principal wire.Pseudonym `json:"principal"`
	Actor     wire.Pseudonym `json:"actor"`
	Fields    jsontext.Value `json:"fields"`
	Persons   []Person       `json:"persons"`
}

// Person is what an entry says about one person, in plaintext. It never leaves the unit in this form.
type Person struct {
	// Pseudonym is p-… for people of the organisation and x-… for external parties.
	Pseudonym string         `json:"pseudonym"`
	Fields    jsontext.Value `json:"fields"`
}

// Draft is an entry that K13 takes. It lacks what depends on its place: time, predecessor and the
// encrypted form of its personal parts.
type Draft struct {
	Key string
	// Component is the number of the component that writes, e.g. k09 for k09-ingest.
	Component string
	Entry     entry.Entry
	// Persons are sorted by pseudonym and have their fields in canonical form.
	Persons []Person
	// Retention is the retention class of the personal parts.
	Retention string
}

// Rules checks entries against a catalogue of event types.
type Rules struct {
	types *contract.Contract
	parts []*contract.Contract
}

// NewRules returns the rules of a catalogue (k13.event-types.v1): the types, with the versions that this release
// writes and the next ones, and the versions that only earlier releases wrote.
func NewRules(types *contract.Contract, earlier ...*contract.Contract) *Rules {
	return &Rules{types, append([]*contract.Contract{types}, earlier...)}
}

// kind returns the version of a type that an entry names. While the units of an installation are updated or rolled
// back one by one, K13 takes what the release before, this one and the next one write (K13 LLD 2.2).
func (r *Rules) kind(name string, version int) (*contract.EvidenceType, bool) {
	for _, part := range r.parts {
		if kind, known := part.EvidenceVersion(name, version); known {
			return kind, !kind.Gone
		}
	}
	return nil, false
}

// Check turns a submission into a draft or says why K13 does not take it. The reasons name fields and
// never their values.
func (r *Rules) Check(caller Caller, submission Submission) (Draft, error) {
	kind, known := r.kind(submission.Type, submission.Version)
	if !known {
		return Draft{}, fmt.Errorf("%w: type or version is not in the catalogue", ErrField)
	}
	if !kind.AllowsWriter(caller.Name.Component) {
		return Draft{}, fmt.Errorf("%w: %s does not write %s", ErrDenied, caller.Name.Component, kind.Name)
	}
	fields, err := canonical(submission.Fields, kind.CheckFields)
	if err != nil {
		return Draft{}, err
	}
	persons, err := concerned(kind, submission.Persons)
	if err != nil {
		return Draft{}, err
	}
	principal, actor, err := attribute(caller, submission)
	if err != nil {
		return Draft{}, err
	}
	draft := Draft{Key: submission.Key, Component: caller.Name.Number(), Persons: persons, Retention: kind.Retention}
	draft.Entry = entry.Entry{
		Type: kind.Name, Version: kind.Version, Source: caller.Name.String(), Area: caller.Area,
		Run: caller.Run, Purpose: caller.Purpose, Principal: principal, Actor: actor, Fields: fields,
	}
	return draft, draft.checkSize()
}

// Own returns the draft of an entry that the chain writes about itself, in a run of its own.
func (r *Rules) Own(name identity.Name, kind string, fields any) (Draft, error) {
	text, err := json.Marshal(fields)
	if err != nil {
		return Draft{}, fmt.Errorf("encode an entry %s: %w", kind, err)
	}
	version := 0 // that of a type which is not in the catalogue
	if known, found := r.types.EvidenceType(kind); found {
		version = known.Version
	}
	return r.Check(Caller{Name: name, Purpose: ownPurpose, Run: wire.NewID()}, Submission{
		Type: kind, Version: version, Fields: text,
	})
}

// canonical returns the canonical form of fields that pass a check.
func canonical(fields jsontext.Value, check func([]byte) error) (jsontext.Value, error) {
	if err := check(fields); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrField, err)
	}
	text, err := wire.CanonicalJSON(fields)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrField, err)
	}
	return text, nil
}

// concerned returns what an entry says about people in the form of a draft.
func concerned(kind *contract.EvidenceType, named []Person) ([]Person, error) {
	var persons []Person
	for _, person := range named {
		fields, err := canonical(person.Fields, kind.CheckPersonal)
		if err != nil {
			return nil, err
		}
		persons = append(persons, Person{person.Pseudonym, fields})
	}
	slices.SortFunc(persons, func(a, b Person) int { return strings.Compare(a.Pseudonym, b.Pseudonym) })
	for index := 1; index < len(persons); index++ {
		if persons[index-1].Pseudonym == persons[index].Pseudonym {
			return nil, fmt.Errorf("%w: persons names somebody twice", ErrField)
		}
	}
	return persons, nil
}

// attribute returns who is behind an entry. The token of the call decides, and what the entry says must
// agree with it. Without a token only K02, which issues them, and K14, which works while K02 does not,
// may name somebody.
func attribute(caller Caller, submission Submission) (principal, actor wire.Pseudonym, err error) {
	named := submission.Principal != "" || submission.Actor != ""
	switch {
	case caller.Signed && differs(submission.Principal, caller.Principal),
		caller.Signed && differs(submission.Actor, caller.Actor):
		return "", "", fmt.Errorf("%w: principal or actor differ from the token", ErrDenied)
	case caller.Signed:
		return caller.Principal, caller.Actor, nil
	case named && !evidence.NamesPeople(caller.Name.Component):
		return "", "", fmt.Errorf("%w: %s names a person without that person's token", ErrDenied,
			caller.Name.Component)
	}
	return submission.Principal, submission.Actor, nil
}

// differs reports whether an entry names somebody else than the token.
func differs(named, proven wire.Pseudonym) bool {
	return named != "" && named != proven
}

// checkSize refuses an entry that would not fit into the log before it gets a place and before K18 has
// to make keys for it. Time and predecessor have a fixed length, so any values will do. A personal part
// is counted with less than it will need; its exact size is known only with its key.
func (d Draft) checkSize() error {
	sized := d.Entry
	sized.Time, sized.Previous = wire.Now(), entry.Empty
	for _, person := range d.Persons {
		sized.PersonalParts = append(sized.PersonalParts, entry.PersonalPart{
			Ring: person.Pseudonym, Key: wire.KeyRef(person.Pseudonym), Ciphertext: person.Fields,
		})
	}
	_, err := sized.Canonical()
	return err
}

// Matches reports whether a stored entry has the content of the draft, as far as everybody can see it:
// what it says about people is encrypted, so only the people themselves are compared. Time and
// predecessor belong to the place and not to the content.
func (d Draft) Matches(stored entry.Entry) bool {
	return same(d.Entry, stored) &&
		slices.EqualFunc(d.Persons, stored.PersonalParts, func(person Person, part entry.PersonalPart) bool {
			return person.Pseudonym == part.Person()
		})
}

// Equal reports whether two drafts have the same content.
func (d Draft) Equal(other Draft) bool {
	return same(d.Entry, other.Entry) && slices.EqualFunc(d.Persons, other.Persons, func(a, b Person) bool {
		return a.Pseudonym == b.Pseudonym && string(a.Fields) == string(b.Fields)
	})
}

// same reports whether two entries say the same, apart from their places and personal parts.
func same(a, b entry.Entry) bool {
	return a.Type == b.Type && a.Version == b.Version && a.Source == b.Source &&
		a.Area == b.Area && a.Run == b.Run && a.Purpose == b.Purpose &&
		a.Principal == b.Principal && a.Actor == b.Actor &&
		string(a.Fields) == string(b.Fields)
}
