// Package secrets reads the credentials of the providers from K18 and keeps them in memory for as long
// as K18 allows (K10 LLD 6, K18 LLD part 3).
package secrets

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	// holder is this unit; K18 gives a value only to its owner.
	holder  = "k10-adapter"
	keeper  = "k18-secrets"
	reading = "readSecretValue"
	purpose = "system.secret-read"
	subject = "mycelvion.k18.secrets"

	// readTime bounds a question to K18.
	readTime = 5 * time.Second
	// pause keeps many calls from asking a service that has just not answered.
	pause = 2 * time.Second
	// again is the shortest time after which a value that a provider refuses is read again.
	again = time.Minute
)

var (
	//go:embed generated/k18.secrets.v1.json
	contractText []byte
	//go:embed generated/k18.events.v1.json
	eventsText []byte
)

var (
	// Contract is k18.secrets.v1.
	Contract = contract.MustLoad(contractText)
	// Events is k18.events.v1.
	Events = contract.MustLoad(eventsText)
)

// Provider describes K18 for a client of this unit. Without it no value can be read, which halts the
// calls that need one.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: keeper, Address: address, Contract: Contract, Failure: "halted.keys", Timeout: readTime,
	}
}

// Store implements calls.Credentials.
type Store struct {
	calls     *client.Client
	catalogue *problem.Catalogue
	now       func() time.Time

	mu    sync.Mutex
	known map[string]*held
}

// held is one credential. Its lock is also held while K18 is asked, so that many calls ask once.
type held struct {
	// changes counts what K18 has reported about the credential; it changes without the lock.
	changes atomic.Int64
	refused atomic.Bool

	mu sync.Mutex
	// seen is the number of changes the value has seen.
	seen    int64
	value   string
	read    time.Time
	until   time.Time
	failure error
}

// New returns a store that has nothing yet and asks K18 when a value is needed.
func New(calls *client.Client, catalogue *problem.Catalogue) *Store {
	return &Store{calls: calls, catalogue: catalogue, now: time.Now, known: map[string]*held{}}
}

// Follow gives up a value as soon as K18 says that it has changed. Without the event transport a value
// is read again when its time is over or a provider refuses it.
func (s *Store) Follow(bus *events.Bus) error {
	return bus.Watch(Events, subject, s.changed)
}

// changed takes an event, which the bus has checked against the contract.
func (s *Store) changed(event events.Event) {
	var change struct {
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := event.Decode(&change); err == nil && change.Owner == holder {
		s.find(change.Name).changes.Add(1)
	}
}

// Refused implements calls.Credentials: the next call reads the value again, unless it was read less
// than a minute ago.
func (s *Store) Refused(ref string) {
	s.find(nameIn(ref)).refused.Store(true)
}

// Value implements calls.Credentials.
func (s *Store) Value(ctx context.Context, ref string) (string, error) {
	name := nameIn(ref)
	kept := s.find(name)
	kept.mu.Lock()
	defer kept.mu.Unlock()
	now, changes := s.now(), kept.changes.Load()
	age := now.Sub(kept.read)
	if kept.seen == changes {
		if kept.failure != nil && age < pause {
			return "", kept.failure
		}
		if now.Before(kept.until) && (!kept.refused.Load() || age < again) {
			return kept.value, nil
		}
	}
	value, lasts, err := s.ask(ctx, name)
	kept.refused.Store(false)
	kept.seen, kept.value, kept.read, kept.until, kept.failure = changes, value, now, now.Add(lasts), err
	return value, err
}

// find returns the place of a credential.
func (s *Store) find(name string) *held {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known[name] == nil {
		s.known[name] = &held{}
	}
	return s.known[name]
}

// ask reads a value from K18 and returns it with the time for which it may be kept. It is read for
// everybody who waits for it, so the end of one call does not end the reading.
func (s *Store) ask(ctx context.Context, name string) (value string, lasts time.Duration, err error) {
	call, _ := callctx.From(ctx)
	call.Purpose, call.Token, call.Deadline = purpose, nil, time.Time{}
	ctx, cancel := callctx.With(context.WithoutCancel(ctx), call)
	defer cancel()
	var answer struct {
		Value string `json:"value"`
		Keep  int    `json:"cache_max_s"`
	}
	path := map[string]string{"owner": holder, "name": name}
	_, err = s.calls.Call(ctx, reading, client.Input{Path: path}, &answer)
	received, answered := client.Received(err)
	switch {
	case answered && (received.Class == problem.Forbidden || received.Class == problem.Invalid):
		return "", 0, s.catalogue.New("unavailable.credential", problem.Via(keeper, reading, received))
	case err != nil:
		return "", 0, err
	case answer.Value == "" || strings.ContainsFunc(answer.Value, unfit):
		return "", 0, s.catalogue.New("unavailable.credential", problem.WithCause(
			fmt.Errorf("the value of %s is empty or has characters that no header carries", name)))
	}
	return answer.Value, time.Duration(answer.Keep) * time.Second, nil
}

// unfit reports a character that a value in a header cannot have, e.g. the end of a line.
func unfit(character rune) bool {
	return character <= ' ' || character > '~'
}

// nameIn returns the name in a reference of this unit, e.g. main in secret/k10-adapter/main. The
// contract has checked the form.
func nameIn(ref string) string {
	return strings.TrimPrefix(ref, "secret/"+holder+"/")
}
