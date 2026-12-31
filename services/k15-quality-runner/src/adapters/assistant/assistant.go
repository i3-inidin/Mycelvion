// Package assistant asks K05 the questions of the test sets, the way K01 does for a person: each one in
// a conversation of its own, with the answer as a stream (K15 LLD 4.2; contract k05.assistant.v1).
package assistant

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

const (
	// silence is how long K05 may say nothing. It sends a sign of life at least every 5 seconds.
	silence = 15 * time.Second
	// tidying is the time that the deletion of a conversation may take.
	tidying = 10 * time.Second
)

//go:embed generated/k05.assistant.v1.json
var contractText []byte

// Contract is the interface of K05.
var Contract = contract.MustLoad(contractText)

// Provider describes K05 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k05", Address: address, Contract: Contract, Failure: "unavailable.provider", Timeout: silence,
	}
}

// Assistant is K05 as the test people see it.
type Assistant struct {
	as  func(person string) *client.Client
	log *slog.Logger
}

// New returns the assistant. The function returns a client for Provider that calls with the tokens of a
// test person.
func New(as func(person string) *client.Client, log *slog.Logger) *Assistant {
	return &Assistant{as: as, log: log}
}

// conversation is what the runner needs to know of a conversation.
type conversation struct {
	ID wire.ID `json:"id"`
}

// Ask asks a question in the run of the context and returns the answer in the form in which it is judged.
// An error says that the question could not be asked, and nothing about the assistant.
func (a *Assistant) Ask(ctx context.Context, question testsets.Question) (judging.Answer, error) {
	calls := a.as(question.Person)
	var begun conversation
	_, err := calls.Call(ctx, "startConversation", client.Input{Body: struct {
		Language string `json:"language,omitzero"`
	}{question.Case.Language}}, &begun)
	if err != nil {
		return judging.Answer{}, err
	}
	defer a.remove(ctx, calls, begun)
	since := time.Now()
	answer, err := a.listen(ctx, calls, begun, question.Case, since)
	if wait, busy := waitOnce(err); busy {
		select {
		case <-ctx.Done():
		case <-time.After(wait):
			answer, err = a.listen(ctx, calls, begun, question.Case, since)
		}
	}
	return answer, err
}

// waitOnce says whether the one predefined repeat of a question is due: K05 has too much to do, has not
// begun with the question, and names a time after which it can (k05.errors.v1, unavailable.overloaded).
func waitOnce(err error) (time.Duration, bool) {
	received, answered := client.Received(err)
	if !answered || !received.HasReason("unavailable.overloaded") || received.RetryAfter <= 0 {
		return 0, false
	}
	return received.RetryAfter, true
}

// errDone ends a stream after its answer.
var errDone = errors.New("the answer is complete")

// listen asks a question and follows the stream until its answer. The times are those of somebody who has
// waited in front of the screen since a time.
func (a *Assistant) listen(
	ctx context.Context, calls *client.Client, in conversation, asked testsets.Case, since time.Time,
) (judging.Answer, error) {
	first, taken := time.Duration(0), false
	var said answer
	err := calls.Watch(ctx, "ask", client.Input{
		Path: map[string]string{"conversation": string(in.ID)},
		Body: question{Text: asked.Question, Stream: true, Spaces: asked.Spaces},
	}, silence, func(name string, data []byte) error {
		taken = true
		switch {
		case name == "claim" && first == 0:
			first = time.Since(since)
		case name == "done":
			if err := json.Unmarshal(data, &said); err != nil {
				return fmt.Errorf("read the answer: %w", err)
			}
			return errDone
		}
		return nil
	})
	switch {
	case errors.Is(err, errDone):
		return said.judged(first, time.Since(since)), nil
	case isResult(err, taken):
		a.log.WarnContext(ctx, "a question of a test set has no answer", "run", runOf(ctx), "error", err)
		return judging.Answer{Outcome: judging.Unavailable}, nil
	}
	return judging.Answer{}, err
}

// isResult reports whether K05 has taken a question and could not answer it, which says something about
// the assistant. Everything else, such as a halt, a missing right or a K05 that is not there, says
// nothing about it.
func isResult(err error, taken bool) bool {
	received, answered := client.Received(err)
	if !answered {
		return taken
	}
	switch received.Class {
	case problem.Internal:
		return true
	case problem.Unavailable:
		return !received.HasReason("unavailable.not_built") && !received.HasReason("unavailable.overloaded")
	default:
		return false
	}
}

// remove deletes a conversation, also when the time for the question is over. One that stays does not
// change the result: K05 deletes it when its retention ends.
func (a *Assistant) remove(ctx context.Context, calls *client.Client, done conversation) {
	call, _ := callctx.From(ctx)
	call.Deadline = time.Now().Add(tidying)
	own, end := callctx.With(context.WithoutCancel(ctx), call)
	defer end()
	input := client.Input{Path: map[string]string{"conversation": string(done.ID)}}
	if _, err := calls.Call(own, "deleteConversation", input, nil); err != nil {
		a.log.WarnContext(ctx, "a conversation of a test person is not deleted", "run", call.Run, "error", err)
	}
}

// runOf returns the run of a question for the log.
func runOf(ctx context.Context) wire.ID {
	call, _ := callctx.From(ctx)
	return call.Run
}
