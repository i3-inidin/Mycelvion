// Package intake decides whether K13 takes an entry (K13 LLD 2.1 and 2.2): its type and fields are in
// the catalogue, the component may write the type, and whoever is named stands behind the call.
package intake

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

var (
	// ErrField is wrapped by every reason why an entry does not match its event type.
	ErrField = errors.New("the entry does not match its event type")
	// ErrDenied is wrapped when a component may not write what it sent.
	ErrDenied = errors.New("the component may not write this entry")
	// ErrNotBuilt is returned for entries with personal parts, which need keys from K18.
	ErrNotBuilt = errors.New("personal parts are not built yet")
)

// Caller is who writes, in which context.
type Caller struct {
	// Workload is the name in the certificate, Source its full form.
	Workload, Source string
	Purpose          string
	Run              wire.ID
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

// Person is the personal part of an entry for one person, in plaintext.
type Person struct {
	Pseudonym wire.Pseudonym `json:"pseudonym"`
	Fields    jsontext.Value `json:"fields"`
}

// Draft is an entry that K13 takes. It lacks only its place: time and predecessor.
type Draft struct {
	Key   string
	Entry entry.Entry
}

// Rules checks entries against a catalogue of event types.
type Rules struct {
	types *contract.Contract
}

// NewRules returns the rules of a catalogue (k13.event-types.v1).
func NewRules(types *contract.Contract) *Rules {
	return &Rules{types}
}

// Check turns a submission into a draft or says why K13 does not take it. The reasons name fields and
// never their values.
func (r *Rules) Check(caller Caller, submission Submission) (Draft, error) {
	kind, known := r.types.EvidenceType(submission.Type)
	if !known || kind.Version != submission.Version {
		return Draft{}, fmt.Errorf("%w: type or version is not in the catalogue", ErrField)
	}
	if !kind.AllowsWriter(caller.Workload) {
		return Draft{}, fmt.Errorf("%w: %s does not write %s", ErrDenied, caller.Workload, kind.Name)
	}
	if err := kind.CheckFields(submission.Fields); err != nil {
		return Draft{}, fmt.Errorf("%w: %w", ErrField, err)
	}
	if len(submission.Persons) > 0 {
		return Draft{}, ErrNotBuilt
	}
	principal, actor, err := attribute(caller, submission)
	if err != nil {
		return Draft{}, err
	}
	fields, err := wire.CanonicalJSON(submission.Fields)
	if err != nil {
		return Draft{}, fmt.Errorf("%w: %w", ErrField, err)
	}
	draft := Draft{Key: submission.Key, Entry: entry.Entry{
		Type: kind.Name, Version: kind.Version, Source: caller.Source, Area: caller.Area,
		Run: caller.Run, Purpose: caller.Purpose, Principal: principal, Actor: actor, Fields: fields,
	}}
	return draft, draft.checkSize()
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
	case named && !evidence.NamesPeople(caller.Workload):
		return "", "", fmt.Errorf("%w: %s names a person without that person's token", ErrDenied, caller.Workload)
	}
	return submission.Principal, submission.Actor, nil
}

// differs reports whether an entry names somebody else than the token.
func differs(named, proven wire.Pseudonym) bool {
	return named != "" && named != proven
}

// checkSize refuses an entry that would not fit into the log before it gets a place. Time and
// predecessor have a fixed length, so any values will do.
func (d Draft) checkSize() error {
	sized := d.Entry
	sized.Time, sized.Previous = wire.Now(), entry.Empty
	_, err := sized.Canonical()
	return err
}

// Matches reports whether a stored entry has the content of the draft. Time and predecessor belong to
// the place and not to the content.
func (d Draft) Matches(stored entry.Entry) bool {
	own := d.Entry
	return own.Type == stored.Type && own.Version == stored.Version && own.Source == stored.Source &&
		own.Area == stored.Area && own.Run == stored.Run && own.Purpose == stored.Purpose &&
		own.Principal == stored.Principal && own.Actor == stored.Actor &&
		string(own.Fields) == string(stored.Fields)
}
