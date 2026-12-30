// Package registry asks K04 which models are admitted in an area (K10 LLD 3.1; contracts
// k04.registry.v1 and k04.events.v1).
package registry

import (
	"context"
	_ "embed"
	"net/url"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/answers"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

const (
	purpose = "system.admissions"
	// kind is what K04 calls the entries of models.
	kind = "model"
	// timeout bounds one question. Every call that waits for the answer halts then.
	timeout = 2 * time.Second
	// longest is how long K10 uses an answer without a new one, whatever K04 says (K10 LLD 3.1).
	longest = time.Minute
	// atATime is the number of questions that one call may have under way.
	atATime = 8
	// maxKnown bounds the memory; with more models and areas K04 is asked more often.
	maxKnown = 20_000

	subjectAdmissions = "mycelvion.k04.admissions"
	subjectEntries    = "mycelvion.k04.entries"
)

var (
	//go:embed generated/k04.registry.v1.json
	registryText []byte
	//go:embed generated/k04.events.v1.json
	eventsText []byte

	// Contract is the interface of K04.
	Contract = contract.MustLoad(registryText)
	// Events are what K04 tells the others.
	Events = contract.MustLoad(eventsText)
)

// Provider describes K04 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// place is a model in an area.
type place struct {
	area  wire.Area
	model string
}

// Admissions knows what K04 has admitted, from K04 or from its last answer.
type Admissions struct {
	calls *client.Client
	kept  *answers.Kept[place, routing.Admission]
}

// NewAdmissions returns the admissions of K04. The client is one for Provider.
func NewAdmissions(calls *client.Client, catalogue *problem.Catalogue) *Admissions {
	made := &Admissions{calls: calls}
	made.kept = answers.Keep(maxKnown, catalogue, made.ask)
	return made
}

// Of implements routing.Admissions.
func (a *Admissions) Of(ctx context.Context, area wire.Area, models []string) ([]routing.Admission, error) {
	found, failures := make([]routing.Admission, len(models)), make([]error, len(models))
	places := make(chan struct{}, atATime)
	var all sync.WaitGroup
	for index, model := range models {
		places <- struct{}{}
		all.Go(func() {
			defer func() { <-places }()
			found[index], failures[index] = a.kept.Of(ctx, place{area, model})
		})
	}
	all.Wait()
	for _, failure := range failures {
		if failure != nil {
			return nil, failure
		}
	}
	return found, nil
}

// ask asks K04 about the admission in force. A model that K04 does not know is not admitted.
func (a *Admissions) ask(ctx context.Context, about place) (routing.Admission, time.Duration, error) {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var answer struct {
		Admitted bool `json:"admitted"`
		Limits   struct {
			DataClasses []string `json:"data_classes"`
		} `json:"limits"`
		MaxAge int `json:"max_age"`
	}
	query := url.Values{"kind": {kind}, "subject": {about.model}, "area": {string(about.area)}}
	if _, err := a.calls.Call(ctx, "checkAdmission", client.Input{Query: query}, &answer); err != nil {
		return routing.Admission{}, 0, err
	}
	age := min(time.Duration(answer.MaxAge)*time.Second, longest)
	return routing.Admission{Admitted: answer.Admitted, DataClasses: answer.Limits.DataClasses}, age, nil
}

// Watch lets the events of K04 end answers early. An event that gets lost only means that an answer
// is used until its time is over.
func (a *Admissions) Watch(bus *events.Bus) error {
	for _, subject := range []string{subjectAdmissions, subjectEntries} {
		if err := bus.Watch(Events, subject, a.changed); err != nil {
			return err
		}
	}
	return nil
}

// changed forgets a model in all areas, because an entry can belong to another area than its
// admissions.
func (a *Admissions) changed(event events.Event) {
	var about struct {
		Kind    string `json:"kind"`
		Subject string `json:"subject"`
	}
	if err := event.Decode(&about); err != nil || about.Kind != kind {
		return
	}
	a.kept.Forget(func(each place) bool { return each.model == about.Subject })
}
