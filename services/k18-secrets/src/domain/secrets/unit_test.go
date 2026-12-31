// The rules with everything around them in memory, and what the tests do with them.

package secrets_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	dora = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	emil = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")

	holder  = "k10-adapter"
	because = "the provider has sent us another one"
	leaked  = "somebody has sent it around by mail"
)

// models is the credential of a provider of models.
var models = secrets.Secret{Owner: holder, Name: "models"}

// unit is the rules with everything around them in memory.
type unit struct {
	*secrets.Custody
	*secrets.Administration
	*secrets.Upkeep

	t     *testing.T
	store *store
	chain *chain
	seals *seals
}

// open returns a unit without any secret.
func open(t *testing.T) *unit {
	t.Helper()
	stored, proven, sealed := &store{kept: map[secrets.Secret][]secrets.Version{}}, &chain{}, &seals{}
	return &unit{
		secrets.NewCustody(stored, sealed, proven, api.Catalogue, time.Hour),
		secrets.NewAdministration(stored, sealed, proven, api.Catalogue),
		secrets.NewUpkeep(stored, stored, proven), t, stored, proven, sealed,
	}
}

// justNow returns somebody who has signed in a moment ago.
func justNow(person wire.Pseudonym) secrets.Administrator {
	return secrets.Administrator{Person: person, SignedIn: time.Now()}
}

// put lets dora store a value. The one before stays readable for some seconds.
func (u *unit) put(value string, overlap int) (*secrets.Meta, error) {
	wanted := secrets.NewVersion{Kind: "other", Value: value, Overlap: overlap, Reason: because}
	return u.Put(u.t.Context(), models, wanted, justNow(dora))
}

// has fills an empty unit with values that follow each other, each with a day of overlap.
func (u *unit) has(values ...string) {
	u.t.Helper()
	for _, value := range values {
		if _, err := u.put(value, secrets.StandardOverlap); err != nil {
			u.t.Fatal(err)
		}
	}
}

// read returns the value that the holder gets for a version, or the code of the refusal.
func (u *unit) read(number int) string {
	given, err := u.Read(u.t.Context(), holder, models, number)
	if err != nil {
		return codeOf(err)
	}
	return given.Value
}

// states returns what has become of the versions, the newest first, e.g. "2 current".
func (u *unit) states() []string {
	var states []string
	for _, version := range u.store.kept[models] {
		states = append(states, fmt.Sprintf("%d %s", version.Number, version.State))
	}
	return states
}

// told returns what the holder was told, e.g. "rotated 2".
func (u *unit) told() []string {
	var told []string
	for _, news := range u.store.news {
		told = append(told, fmt.Sprintf("%s %d", news.Change, news.Version))
	}
	return told
}

// expect fails the test unless two lists are the same.
func (u *unit) expect(what string, got []string, expected ...string) {
	u.t.Helper()
	if !slices.Equal(got, expected) {
		u.t.Errorf("%s: %q, expected %q", what, got, expected)
	}
}

// codeOf returns the code of an error, or its text when it is none that callers get.
func codeOf(err error) string {
	if found, known := problem.As(err); known {
		return found.Code
	}
	return fmt.Sprint(err)
}
