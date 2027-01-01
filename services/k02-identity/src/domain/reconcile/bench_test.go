// An IDM, a ledger and people in memory for the tests of the reconciler.

package reconcile_test

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory/directorytest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

const (
	issuer   = "https://idm.example.org"
	interval = 15 * time.Minute
)

// there is an IDM that says what a test wants. It has the groups of its people and the extra ones.
type there struct {
	accounts []reconcile.Entry
	groups   []string
	// hidden have an account that is not in the listing.
	hidden []string
	// silence is what every request ends with, doubt every request about one person.
	silence, doubt error
	// during runs while the IDM is asked for its people.
	during func()
}

// People implements reconcile.IDM.
func (i *there) People(context.Context) ([]reconcile.Entry, error) {
	if i.during != nil {
		i.during()
	}
	return slices.Clone(i.accounts), i.silence
}

// HasPerson implements reconcile.IDM.
func (i *there) HasPerson(_ context.Context, subject string) (bool, error) {
	return slices.Contains(i.hidden, subject), i.doubt
}

// HasGroup implements reconcile.IDM.
func (i *there) HasGroup(_ context.Context, group string) (bool, error) {
	return slices.Contains(i.groups, group), i.silence
}

// ledger keeps in memory what the database keeps for all instances.
type ledger struct {
	people  *directorytest.People
	due     time.Time
	last    reconcile.Last
	missing map[string]time.Time
	results []reconcile.Result
	settled int
	// outage is that of the database.
	outage error
}

// Claim implements reconcile.Ledger.
func (l *ledger) Claim(
	_ context.Context, connection reconcile.Connection,
) (bool, reconcile.Last, error) {
	if l.outage != nil || time.Now().Before(l.due) {
		return false, l.last, l.outage
	}
	l.due = time.Now().Add(connection.Interval)
	return true, l.last, nil
}

// Present implements reconcile.Ledger.
func (l *ledger) Present(
	_ context.Context, issuer string,
) (map[string]directory.Source, time.Time, error) {
	found := map[string]directory.Source{}
	for subject, person := range l.people.All {
		if subject.Issuer == issuer && !person.Left() {
			found[subject.ID] = person.Source
		}
	}
	return found, time.Now(), nil
}

// Missing implements reconcile.Ledger.
func (l *ledger) Missing(
	_ context.Context, _ string, groups []string, grace time.Duration,
) ([]string, error) {
	before := l.missing
	l.missing = map[string]time.Time{}
	var held []string
	for _, group := range groups {
		since, known := before[group]
		if !known {
			since = time.Now()
		}
		if l.missing[group] = since; time.Since(since) < grace {
			held = append(held, group)
		}
	}
	return held, nil
}

// Settle implements reconcile.Ledger.
func (l *ledger) Settle(context.Context) { l.settled++ }

// Finish implements reconcile.Ledger.
func (l *ledger) Finish(_ context.Context, _ reconcile.Connection, result reconcile.Result) error {
	l.results = append(l.results, result)
	l.last.Failed, l.last.Notice = result.Failed, result.Notice
	if result.Failed {
		l.due = time.Now().Add(time.Minute)
	} else {
		l.last.Compared = time.Now()
	}
	return l.outage
}

// bench is a reconciler with everything around it.
type bench struct {
	*there
	*ledger

	t     *testing.T
	own   *directory.Directory
	vault *directorytest.Vault
	runs  *reconcile.Reconciler
}

// newBench returns a reconciler for an IDM whose group g-staff may use the platform.
func newBench(t *testing.T, rule directory.Rule) *bench {
	t.Helper()
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people := directorytest.NewPeople()
	made := &bench{there: &there{groups: []string{"g-staff"}}, ledger: &ledger{people: people}, t: t}
	made.vault = &directorytest.Vault{}
	rule.Allowed, rule.Listed = []string{"g-staff"}, true
	made.own = directory.New(people, made.vault, areas, directory.Rules{issuer: rule})
	made.runs = reconcile.New(reconcile.Connection{ID: "staff", Issuer: issuer, Interval: interval},
		made.there, made.own, made.ledger, slog.New(slog.NewTextHandler(t.Output(), nil)))
	return made
}

// account returns somebody with an account at the IDM. Their user name is their subject in capitals.
func account(subject string, groups ...string) reconcile.Entry {
	return reconcile.Entry{
		Subject: subject, Active: new(true), Names: directory.Names{User: strings.ToUpper(subject)}, Groups: groups,
	}
}

// signIn lets people come in who are in the allowed group.
func (b *bench) signIn(subjects ...string) {
	b.t.Helper()
	for _, subject := range subjects {
		_, _, err := b.own.SignIn(b.t.Context(), directory.Observation{
			Subject: directory.Subject{Issuer: issuer, ID: subject},
			Names:   directory.Names{User: strings.ToUpper(subject)}, Groups: []string{"g-staff"},
		})
		if err != nil {
			b.t.Fatal(err)
		}
	}
}

// compare makes the reconciler work for some time and returns the results of the comparisons. The end lies
// between two of the moments at which the reconciler asks whether one is due.
func (b *bench) compare(length time.Duration) []reconcile.Result {
	b.t.Helper()
	b.results = nil
	ctx, end := context.WithTimeout(b.t.Context(), length+2*time.Second)
	defer end()
	if err := b.runs.Run(ctx); err != nil {
		b.t.Error(err)
	}
	return b.results
}

// state returns the state of somebody in the directory, or nothing.
func (b *bench) state(subject string) directory.State {
	return b.people.All[directory.Subject{Issuer: issuer, ID: subject}].State
}
