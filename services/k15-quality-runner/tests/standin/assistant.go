// Package standin plays the components that the quality runner asks. They serve the real contracts over
// real connections and check what they get; what they answer is up to the test. Nothing here is a model or
// says how good one is.
package standin

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/assistant"
)

// Reply is what K05 does with a question.
type Reply struct {
	// Refusal is the reason of the error with which K05 does not even begin, such as halted.halt.
	Refusal string
	// Claims go out one after the other before the end.
	Claims []Claim
	// Failure is the reason of the error that comes in place of the answer.
	Failure string
	// Answer has the fields of the answer beside those that every answer has. Without it the stream breaks
	// off.
	Answer map[string]any
}

// Claim is a claim of an answer.
type Claim struct {
	Text      string     `json:"text"`
	Status    string     `json:"status"`
	Citations []Citation `json:"citations"`
}

// Citation is a passage behind a claim.
type Citation struct {
	Passage  wire.ID           `json:"passage"`
	Title    string            `json:"title,omitzero"`
	Link     string            `json:"link,omitzero"`
	Status   string            `json:"status"`
	Evidence *wire.EvidenceRef `json:"evidence,omitzero"`
}

// Answered returns a reply with claims, whose entry in the evidence chain is given.
func Answered(entry wire.EvidenceRef, claims ...Claim) Reply {
	return Reply{Claims: claims, Answer: map[string]any{
		"outcome": "answered", "claims": claims, "status": "authoritative", "evidence": entry,
	}}
}

// Abstained returns a reply without claims for a reason.
func Abstained(entry wire.EvidenceRef, reason string) Reply {
	return Reply{Answer: map[string]any{"outcome": "abstained", "abstention": reason, "evidence": entry}}
}

// Asked is a question that came in.
type Asked struct {
	Person   wire.Pseudonym
	Purpose  string
	Run      wire.ID
	Language string
	Question string
	Spaces   []string
}

// Assistant stands in for K05.
type Assistant struct {
	// Address is where it answers.
	Address string

	catalogue *problem.Catalogue

	mu      sync.Mutex
	replies func(asked Asked) Reply
	asked   []Asked
	// open are the conversations that are not deleted, with their languages.
	open map[wire.ID]string
	// kept says that no conversation can be deleted.
	kept bool
}

// StartAssistant starts a K05 that finds nothing about any question.
func StartAssistant(t *testing.T, kernel *trusttest.Kernel) *Assistant {
	t.Helper()
	made := &Assistant{catalogue: servicetest.Catalogue(t, "k05"), open: map[wire.ID]string{}}
	made.Reply(func(Asked) Reply {
		return Abstained(wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}, "no_evidence")
	})
	made.Address = kernel.Serve("k05", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k05"),
		Provided: []server.Provided{{Contract: assistant.Contract, Handlers: server.Handlers{
			"startConversation": made.start, "ask": made.ask, "deleteConversation": made.remove,
		}}},
	})
	return made
}

// Reply lets a function decide what comes back for every question.
func (a *Assistant) Reply(replies func(asked Asked) Reply) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.replies = replies
}

// Keep lets every deletion of a conversation fail.
func (a *Assistant) Keep() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.kept = true
}

// Asked returns all questions so far.
func (a *Assistant) Asked() []Asked {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asked)
}

// Open returns the number of conversations that are not deleted.
func (a *Assistant) Open() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.open)
}

// start begins a conversation.
func (a *Assistant) start(_ context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Language string `json:"language"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id := wire.NewID()
	a.open[id] = wanted.Language
	return server.JSON(http.StatusCreated, map[string]any{"id": id, "created": wire.Now()}), nil
}

// ask notes a question and answers with a stream, as every question of the runner wants it.
func (a *Assistant) ask(_ context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Question string   `json:"question"`
		Stream   bool     `json:"stream"`
		Spaces   []string `json:"spaces"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	call := request.Call
	asked := Asked{call.Token.Subject, call.Purpose, call.Run, "", wanted.Question, wanted.Spaces}
	reply, known := a.reply(wire.ID(request.Path["conversation"]), asked)
	if !known || !wanted.Stream {
		return nil, a.catalogue.New("invalid.not_found")
	}
	if reply.Refusal != "" {
		return nil, a.catalogue.New(reply.Refusal)
	}
	return server.Stream(func(events *server.Events) error { return a.tell(events, asked, reply) }), nil
}

// reply notes a question and returns what comes back, if there is such a conversation.
func (a *Assistant) reply(conversation wire.ID, asked Asked) (Reply, bool) {
	a.mu.Lock()
	language, known := a.open[conversation]
	asked.Language = language
	a.asked = append(a.asked, asked)
	replies := a.replies
	a.mu.Unlock()
	if !known {
		return Reply{}, false
	}
	return replies(asked), true
}

// tell sends the events of a reply.
func (a *Assistant) tell(events *server.Events, asked Asked, reply Reply) error {
	err := events.Send("status", map[string]string{"step": "planning"})
	for _, each := range reply.Claims {
		err = errors.Join(err, events.Send("claim", each))
	}
	switch {
	case err != nil:
		return err
	case reply.Failure != "":
		return a.catalogue.New(reply.Failure)
	case reply.Answer == nil:
		return nil
	}
	whole := map[string]any{"id": wire.NewID(), "question": asked.Question, "made_by_ai": true}
	maps.Copy(whole, reply.Answer)
	return events.Send("done", whole)
}

// remove deletes a conversation.
func (a *Assistant) remove(_ context.Context, request *server.Request) (*server.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.kept {
		return nil, a.catalogue.New("halted.provider")
	}
	delete(a.open, wire.ID(request.Path["conversation"]))
	return server.Empty(http.StatusNoContent), nil
}
