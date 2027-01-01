// The unit that calls the providers and the budgets of K16 as the tests of the gateway need them.

package main

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// carried is a call as k10-adapter got it.
type carried struct {
	Target struct {
		Provider string `json:"provider"`
		Program  string `json:"program"`
		Model    string `json:"model"`
	} `json:"target"`
	Inputs      []string        `json:"inputs"`
	Query       string          `json:"query"`
	Documents   []string        `json:"documents"`
	Messages    []calls.Message `json:"messages"`
	Longest     int             `json:"max_output_tokens"`
	Temperature *float64        `json:"temperature"`

	purpose string
	person  bool
}

// outlet stands in for k10-adapter. Its models answer as soon as they are asked.
type outlet struct {
	neighbour
	calls []carried
	// waits, unless it is nil, gets the reason why the call of a model that says nothing more has ended.
	waits chan error
	// breaks lets an answer end after its first part.
	breaks bool
	// repeats lets an answer go on with what the model was asked last.
	repeats bool
	// happens, unless it is nil, is called when a model has got a call, before it answers.
	happens func()
}

// meanwhile lets something happen while every model works.
func (o *outlet) meanwhile(happens func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.happens = happens
}

// repeat lets every answer go on with the last message, in small parts.
func (o *outlet) repeat() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.repeats = true
}

// breakOff lets every answer end after its first part.
func (o *outlet) breakOff() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.breaks = true
}

// silence lets every model wait until its caller has gone.
func (o *outlet) silence() chan error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.waits = make(chan error, 1)
	return o.waits
}

// got returns the calls so far.
func (o *outlet) got() []carried {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.calls)
}

// words returns what an answer says after its first part.
func (o *outlet) words() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.repeats {
		return []string{"", "asked."}
	}
	asked := o.calls[len(o.calls)-1].Messages
	var parts []string
	for part := range slices.Chunk([]rune(asked[len(asked)-1].Content), 4) {
		parts = append(parts, string(part))
	}
	return parts
}

// generateAt answers in parts.
func (o *outlet) generateAt(_ context.Context, request *server.Request) (*server.Answer, error) {
	waits, err := o.receive(request)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	breaks := o.breaks
	o.mu.Unlock()
	words := o.words()
	return server.Stream(func(events *server.Events) error {
		say := func(text string) error { return events.Send("delta", map[string]string{"text": text}) }
		if err := say("You "); err != nil || breaks {
			return errors.Join(err, o.catalogue.New("unavailable.provider_failed"))
		}
		if waits != nil {
			<-events.Context().Done()
			waits <- events.Context().Err()
			return events.Context().Err()
		}
		for _, word := range words {
			if err := say(word); err != nil {
				return err
			}
		}
		return events.Send("done", map[string]any{
			"finish_reason": "stop", "tokens": map[string]int{"input": 1_000, "output": 10},
		})
	}), nil
}

// embedAt answers with the length of each text.
func (o *outlet) embedAt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return o.whole(ctx, request, func(call carried) (string, any) {
		vectors := make([][]float32, len(call.Inputs))
		for index, text := range call.Inputs {
			vectors[index] = []float32{float32(len(text)), 0.5}
		}
		return "vectors", vectors
	})
}

// rerankAt answers with the length of each document.
func (o *outlet) rerankAt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return o.whole(ctx, request, func(call carried) (string, any) {
		scores := make([]float64, len(call.Documents))
		for index, document := range call.Documents {
			scores[index] = float64(len(document))
		}
		return "scores", scores
	})
}

// whole answers in one piece. The given function says with what, and under which name.
func (o *outlet) whole(
	ctx context.Context, request *server.Request, answer func(call carried) (string, any),
) (*server.Answer, error) {
	waits, err := o.receive(request)
	if err != nil {
		return nil, err
	}
	if waits != nil {
		<-ctx.Done()
		waits <- ctx.Err()
		return nil, ctx.Err()
	}
	name, content := answer(o.got()[len(o.got())-1])
	return server.JSON(http.StatusOK, map[string]any{
		name: content, "tokens": map[string]int{"input": 1_000, "output": 0},
	}), nil
}

// receive notes a call.
func (o *outlet) receive(request *server.Request) (chan error, error) {
	call := carried{purpose: request.Call.Purpose, person: request.Call.Token != nil}
	if err := request.Decode(&call); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls = append(o.calls, call)
	if o.happens != nil {
		o.happens()
	}
	return o.waits, o.take()
}

// booking is a reservation at K16 and what became of it.
type booking struct {
	State string
	// Reserved and Spent are cents of a euro.
	Reserved, Spent float64
	Task, Model     string
	Input, Output   int
	// person is who asked for it, by the token, and purpose that of the last call about it.
	person  wire.Pseudonym
	purpose string
}

// purse stands in for K16 with one budget for every call.
type purse struct {
	neighbour
	// most is the largest amount that it grants.
	most     float64
	bookings map[string]*booking
}

// grant sets the largest amount.
func (p *purse) grant(most float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.most = most
}

// reserve answers the operation of the same name.
func (p *purse) reserve(_ context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Cents float64 `json:"amount_cents"`
		Task  string  `json:"task"`
		Model string  `json:"model"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.take(); err != nil {
		return nil, err
	}
	if wanted.Cents > p.most {
		// The code is one of K16 itself, which the shared catalogue does not have.
		refusal := p.catalogue.New("forbidden.denied")
		refusal.Code = "k16.forbidden.budget"
		return nil, refusal
	}
	id := wire.NewID()
	p.bookings[string(id)] = &booking{
		State: "open", Reserved: wanted.Cents, Task: wanted.Task, Model: wanted.Model,
		person: request.Call.Token.Subject, purpose: request.Call.Purpose,
	}
	return server.JSON(http.StatusCreated, map[string]any{"id": id, "state": "open", "expires": wire.Now()}), nil
}

// commit answers the operation of the same name.
func (p *purse) commit(_ context.Context, request *server.Request) (*server.Answer, error) {
	var bill struct {
		Cents float64 `json:"amount_cents"`
		Model string  `json:"model"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := request.Decode(&bill); err != nil {
		return nil, err
	}
	return p.end(request, "committed", func(of *booking) {
		of.Spent, of.Model, of.Input, of.Output = bill.Cents, bill.Model, bill.Usage.Input, bill.Usage.Output
	})
}

// release answers the operation of the same name.
func (p *purse) release(_ context.Context, request *server.Request) (*server.Answer, error) {
	return p.end(request, "released", func(*booking) {})
}

// end ends a reservation.
func (p *purse) end(request *server.Request, state string, change func(*booking)) (*server.Answer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.take(); err != nil {
		return nil, err
	}
	id := request.Path["reservation"]
	found := p.bookings[id]
	if found == nil || found.State != "open" {
		return nil, p.catalogue.New("invalid.not_found")
	}
	change(found)
	found.State, found.purpose = state, request.Call.Purpose
	return server.JSON(http.StatusOK, map[string]any{"id": id, "state": state, "expires": wire.Now()}), nil
}

// only returns the one booking that there is, or an empty one.
func (p *purse) only() booking {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, each := range p.bookings {
		if len(p.bookings) == 1 {
			return *each
		}
	}
	return booking{}
}
