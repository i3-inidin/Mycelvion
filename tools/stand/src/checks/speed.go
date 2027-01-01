// How long a decision of K03, an entry of K13 and a question for an admission at K04 take at a known load, and
// how many of them there are in a second (ADR-0032, E0-9; K04 LLD 1).

package checks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	chain "github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

const (
	decisionContract = "k03.decision.v1"
	// searcher is the component that asks for decisions about documents, and decider the one that makes them
	// and writes an entry about each.
	searcher = "k09"
	decider  = "k03"
	// searching is the purpose of a question that somebody asks.
	searching = "answer-question"
	// hits is how many documents a decision for a whole search is about (K03 LLD 8).
	hits = 200

	// attempts is how often everything is measured; the one in the middle counts.
	attempts = 3
	// pace is the time from one call to the next at the fixed pace: 50 calls a second.
	pace = 20 * time.Millisecond
	// warming is how long calls are made that count only if they are refused.
	warming = 5 * time.Second
	// pacing is how long the fixed pace lasts: 1,000 calls, so that ten of them are above the 99th percentile.
	pacing = 20 * time.Second
	// crowd is how many callers ask at the same time afterwards, for as long as crowding.
	crowd    = 32
	crowding = 10 * time.Second
)

// task is an operation whose speed is measured.
type task struct {
	contract, operation, purpose string
	// share of the calls has an answer in time if the design keeps its target, which stands in a document.
	share  float64
	target time.Duration
	source string
	// proof is what an entry of the decider says about every call. Without it a call leaves no entry.
	proof string
	// prepare returns the call. All calls of a round belong to the run of the context.
	prepare func(ctx context.Context) (func(ctx context.Context) error, error)
}

// String names the operation.
func (t task) String() string { return t.contract + "/" + t.operation }

// tasks returns what is measured. The calls go through the clients that all units use, so a time is what a
// component has to wait.
func (c callers) tasks() []task {
	return []task{
		{
			contract: decisionContract, operation: "decide", purpose: searching, proof: "f.access read allowed",
			share: 0.99, target: 15 * time.Millisecond, source: "K03 LLD 8", prepare: c.deciding,
		},
		{
			contract: decisionContract, operation: "decideBatch", purpose: searching,
			proof: fmt.Sprintf("k03.decision.batch read %d", hits),
			share: 0.99, target: 20 * time.Millisecond, source: "K03 LLD 8", prepare: c.decidingMany,
		},
		{
			contract: evidenceContract, operation: "writeEntry", purpose: searching, proof: "f.access read allowed",
			share: 0.95, target: 50 * time.Millisecond, source: "K13 LLD 3.1", prepare: c.recording,
		},
		{
			contract: registryContract, operation: "checkAdmission", purpose: "system.admissions",
			share: 0.99, target: 5 * time.Millisecond, source: "K04 LLD 1", prepare: c.checking,
		},
	}
}

// Speed measures the operations on which every other one waits, several times each. A call that is refused,
// or an answer that is not the expected one, leaves the run without any values. It compares nothing yet: the
// values of a machine in CI are not those of the reference hardware.
func Speed(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	calls := callers{stand: stand, units: units, single: true}
	if err := errors.Join(stand.Ready(ctx), calls.released(ctx)); err != nil {
		return fmt.Errorf("the platform is not ready before: %w", err)
	}
	var (
		found  []measurement
		made   []*series
		faults []error
	)
	for _, each := range calls.tasks() {
		one := measurement{task: each}
		for range attempts {
			got, all, err := attempt(ctx, each)
			if err != nil {
				faults = append(faults, fmt.Errorf("%s: %w", each, err))
				break
			}
			one.readings, made = append(one.readings, got), append(made, all)
		}
		found = append(found, one)
	}
	if err := errors.Join(append(faults, calls.undisturbed(ctx, made))...); err != nil {
		return fmt.Errorf("the run has no values: %w", err)
	}
	where, err := machineOf(ctx, stand)
	if err != nil {
		return err
	}
	text, err := report(where, found)
	if err != nil {
		return err
	}
	fmt.Print(text)
	return summed("How fast a decision and an entry are", text)
}

// attempt measures an operation once. The series has all calls, also those before the measurement.
func attempt(ctx context.Context, of task) (reading, *series, error) {
	call := callctx.NewCall(of.purpose)
	ctx, end := callctx.With(ctx, call)
	defer end()
	ask, err := of.prepare(ctx)
	if err != nil {
		return reading{}, nil, err
	}
	first := steady(ctx, pace, warming, ask)
	paced := steady(ctx, pace, pacing, ask)
	many := crowded(ctx, crowd, crowding, ask)
	all := slices.Concat(first, paced, many)
	if err := refusals(all); err != nil {
		return reading{}, nil, err
	}
	got, err := newReading(paced, many)
	if err != nil {
		return reading{}, nil, err
	}
	fmt.Printf("%s: 95 of 100 calls within %s, then %.0f in a second\n", of,
		percentile(got.paced, 0.95).Round(100*time.Microsecond), got.perSecond)
	kept := probe{name: of.String(), proof: of.proof}
	if of.proof != "" {
		kept.writer = decider
	}
	return got, &series{probe: kept, run: call.Run, outcomes: all}, nil
}

// undisturbed checks that nothing is halted after the measurements, and that the evidence chain has an entry
// for every call that has to leave one: a fast answer without its proof is worth nothing (I-03).
func (c callers) undisturbed(ctx context.Context, made []*series) error {
	halted, err := c.halts(ctx)
	faults := []error{err}
	if len(halted) > 0 {
		faults = append(faults, fmt.Errorf("the load has led to halts: %+v", halted))
	}
	for _, each := range made {
		if err := c.proven(ctx, each); err != nil {
			faults = append(faults, fmt.Errorf("%s: %w", each.name, err))
		}
	}
	return errors.Join(faults...)
}

// asker lets somebody sign in and gives the component that searches for them a client of K03. It has its
// token before the first call, as in the middle of a search.
func (c callers) asker(ctx context.Context) (*decision.Client, *person, error) {
	who, err := c.signIn(ctx, "staff-1")
	if err != nil {
		return nil, nil, err
	}
	text, key, err := (&relay{callers: c, who: who, name: searcher}).fetch(ctx, callctx.Call{}, decider)
	if err != nil {
		return nil, nil, fmt.Errorf("a token of %s for %s: %w", searcher, decider, err)
	}
	calls, err := c.client(ctx, searcher, decisionContract, given{text, key})
	return decision.NewClient(calls, problem.Shared(searcher)), who, err
}

// documents returns documents that only this person may read.
func documents(count int, reader wire.Pseudonym) []decision.Resource {
	found := make([]decision.Resource, count)
	for index := range found {
		found[index] = decision.Resource{
			Type: "Document", ID: fmt.Sprintf("speed-%d", index+1), Attributes: map[string]any{
				"area": "default", "data_class": "internal", "source": "stand",
				"readers": []string{}, "reader_persons": []wire.Pseudonym{reader},
			},
		}
	}
	return found
}

// deciding asks whether somebody may read one document.
func (c callers) deciding(ctx context.Context) (func(context.Context) error, error) {
	calls, who, err := c.asker(ctx)
	if err != nil {
		return nil, err
	}
	question := decision.Question{Action: "read", Resource: documents(1, who.id)[0]}
	return func(ctx context.Context) error {
		ctx, end := who.behind(ctx)
		defer end()
		return calls.Require(ctx, question)
	}, nil
}

// decidingMany asks which of all documents of a search somebody may read.
func (c callers) decidingMany(ctx context.Context) (func(context.Context) error, error) {
	calls, who, err := c.asker(ctx)
	if err != nil {
		return nil, err
	}
	found := documents(hits, who.id)
	return func(ctx context.Context) error {
		ctx, end := who.behind(ctx)
		defer end()
		decided, err := calls.DecideAll(ctx, "read", found)
		if err == nil && slices.Contains(decided.Results, false) {
			err = errors.New("a document is refused to its reader")
		}
		return err
	}, nil
}

// recording writes an entry like the one about a decision. It has no personal parts, so K18 has nothing to
// do with it.
func (c callers) recording(ctx context.Context) (func(context.Context) error, error) {
	calls, err := c.client(ctx, decider, evidenceContract, nil)
	if err != nil {
		return nil, err
	}
	writer := chain.NewWriter(decider, calls, problem.Shared(decider))
	return func(ctx context.Context) error {
		_, err := writer.Write(ctx, chain.Entry{Type: "f.access", Fields: map[string]any{
			"decision_id": wire.NewID(), "decision": "allowed", "action": "read", "policy_version": "stand",
			"rules": []string{"default.read.source-rights-persons"}, "resource": "Document/speed",
		}})
		return err
	}, nil
}

// checking asks K04 as K03 does whether something is admitted: a new workflow that somebody has registered and
// somebody else has admitted, so that K04 has to look at all that it knows about an admission.
func (c callers) checking(ctx context.Context) (func(context.Context) error, error) {
	author, authorErr := c.user(ctx, "registry-admins-1", workflowContract)
	other, otherErr := c.user(ctx, "registry-admins-2", workflowContract)
	if err := errors.Join(authorErr, otherErr); err != nil {
		return nil, err
	}
	made, err := author.registers(ctx, "stand-"+strings.ToLower(rand.Text()))
	if err != nil {
		return nil, err
	}
	if err := c.admitted(ctx, author, other, made.Entry); err != nil {
		return nil, err
	}
	calls, err := c.client(ctx, decider, registryContract, nil)
	question := client.Input{Query: url.Values{"kind": {"workflow"}, "subject": {made.Name}, "area": {"default"}}}
	return func(ctx context.Context) error {
		var found struct {
			Admitted bool `json:"admitted"`
		}
		_, err := calls.Call(ctx, "checkAdmission", question, &found)
		if err == nil && !found.Admitted {
			err = errors.New("what is admitted is not admitted")
		}
		return err
	}, err
}
