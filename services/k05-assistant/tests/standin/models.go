// Stand-in for K10: a test says what the models answer.

package standin

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/models"
)

//go:embed generated/k10.errors.v1.json
var modelErrors []byte

// Kind is what an order is for. The stand-in tells it by the form of the answer.
type Kind string

// The kinds of orders.
const (
	Plan      Kind = "queries"
	Draft     Kind = "claims"
	Judgement Kind = "judgement"
)

// piece is how many characters of an answer one event has.
const piece = 9

// Order is an order that came in.
type Order struct {
	Kind    Kind
	Subject wire.Pseudonym
	Purpose string

	Task        string
	Class       string
	Instruction string
	// Request is the last message, Context everything that counts as data.
	Request string
	Context []Material
	Tokens  int
	Stream  bool
}

// Material is one text of the context.
type Material struct {
	Text     string           `json:"text"`
	Passage  wire.ID          `json:"passage"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Document reads the last message, which is a JSON document.
func (o *Order) Document(t *testing.T, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(o.Request), into); err != nil {
		t.Errorf("the last message is no document: %v", err)
	}
}

// Repeat returns the first passages of the context as claims, each with its own text.
func (o *Order) Repeat(most int) []Claim {
	var claims []Claim
	for _, each := range o.Context {
		if each.Passage != "" && len(claims) < most {
			_, text, _ := strings.Cut(each.Text, "\n")
			claims = append(claims, Claim{text, []wire.ID{each.Passage}})
		}
	}
	return claims
}

// Reply is what a model does with an order.
type Reply struct {
	Text string
	// Finish is how the answer ends; empty means that the model has completed it.
	Finish string
	// Reason is the error in place of an answer, e.g. unavailable.providers.
	Reason string
	// Breaks is the error in the middle of a stream; Stops ends the stream there without a word.
	Breaks string
	Stops  bool
	// Wait holds the answer back until it is closed.
	Wait <-chan struct{}
}

// JSON returns a reply that is a JSON document.
func JSON(document any) Reply {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		return Reply{Text: err.Error()}
	}
	return Reply{Text: string(text)}
}

// Claim is a claim that a model writes, with the passages it names.
type Claim struct {
	Text     string    `json:"text"`
	Passages []wire.ID `json:"passages"`
}

// Claims returns a draft with some claims as a reply.
func Claims(claims ...Claim) Reply {
	return JSON(map[string]any{"insufficient": false, "contradiction": nil, "claims": append([]Claim{}, claims...)})
}

// Judge returns a judgement as a reply: supported, partial or unsupported.
func Judge(judgement string) Reply { return JSON(map[string]string{"judgement": judgement}) }

// Models stands in for K10.
type Models struct {
	// Address is where the stand-in listens.
	Address string
	// Errors has every error that K10 can return.
	Errors *problem.Catalogue

	mu      sync.Mutex
	replies map[Kind]func(Order) Reply
	orders  []Order
}

// StartModels starts a K10 whose models plan every question as one search for its own words, answer it with
// the first passage, and find every claim supported.
func StartModels(t *testing.T, kernel *trusttest.Kernel) *Models {
	t.Helper()
	made := &Models{Errors: problem.MustLoad("k10", modelErrors)}
	made.replies = map[Kind]func(Order) Reply{
		Plan: func(order Order) Reply {
			var asked struct {
				Question string `json:"question"`
			}
			order.Document(t, &asked)
			return JSON(map[string]any{
				"question": asked.Question, "queries": []string{asked.Question}, "task": "answer",
				"data_class": "internal", "earlier_sources": false, "remember": []string{},
			})
		},
		Draft:     func(order Order) Reply { return Claims(order.Repeat(1)...) },
		Judgement: func(Order) Reply { return Judge("supported") },
	}
	made.Address = kernel.Serve("k10", server.Settings{
		Catalogue: made.Errors, Verifier: kernel.Issuer.Verifier("k10"),
		Provided: []server.Provided{{Contract: models.Contract, Handlers: server.Handlers{"generate": made.generate}}},
	})
	return made
}

// Set says how the models answer orders of a kind from now on.
func (m *Models) Set(kind Kind, reply func(Order) Reply) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replies[kind] = reply
}

// Orders returns the orders of a kind so far.
func (m *Models) Orders(kind Kind) []Order {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(m.orders), func(order Order) bool { return order.Kind != kind })
}

// generate answers the operation of the same name.
func (m *Models) generate(ctx context.Context, request *server.Request) (*server.Answer, error) {
	order, err := read(request)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	reply := m.replies[order.Kind]
	m.orders = append(m.orders, order)
	m.mu.Unlock()
	if reply == nil {
		return nil, m.Errors.New("invalid.model_input")
	}
	given := reply(order)
	if given.Wait != nil {
		select {
		case <-given.Wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if given.Reason != "" {
		return nil, m.Errors.New(given.Reason)
	}
	if given.Finish == "" {
		given.Finish = "stop"
	}
	if order.Stream {
		return server.Stream(func(events *server.Events) error { return m.stream(events, given) }), nil
	}
	end := ending(given)
	end["output"] = []map[string]any{{"role": "assistant", "content": given.Text}}
	return server.JSON(http.StatusOK, end), nil
}

// stream sends an answer in pieces.
func (m *Models) stream(events *server.Events, given Reply) error {
	text := []rune(given.Text)
	half := len(text) / 2
	for start := 0; start < len(text); start += piece {
		if start >= half && given.Stops {
			return nil
		}
		if start >= half && given.Breaks != "" {
			return m.Errors.New(given.Breaks)
		}
		part := string(text[start:min(start+piece, len(text))])
		if err := events.Send("delta", map[string]string{"text": part}); err != nil {
			return err
		}
	}
	return events.Send("done", ending(given))
}

// ending returns what K10 says at the end of an answer.
func ending(given Reply) map[string]any {
	return map[string]any{
		"model": "test-model", "provider": "test", "finish_reason": given.Finish, "masked": false, "fallbacks": 0,
		"usage":    map[string]any{"input_tokens": 10, "output_tokens": 5, "cost_cents": 0.1},
		"evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte(given.Text))},
	}
}

// read returns the order in a request.
func read(request *server.Request) (Order, error) {
	var body struct {
		Task     string `json:"task"`
		Class    string `json:"data_class"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Context []Material `json:"context"`
		Tokens  int        `json:"max_output_tokens"`
		Stream  bool       `json:"stream"`
		Format  struct {
			Schema struct {
				Properties map[Kind]jsontext.Value `json:"properties"`
			} `json:"schema"`
		} `json:"response_format"`
	}
	if err := request.Decode(&body); err != nil {
		return Order{}, err
	}
	order := Order{
		Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose, Task: body.Task, Class: body.Class,
		Context: body.Context, Tokens: body.Tokens, Stream: body.Stream,
	}
	for _, each := range body.Messages {
		if each.Role == "system" {
			order.Instruction += each.Content
		} else {
			order.Request = each.Content
		}
	}
	for _, kind := range []Kind{Plan, Draft, Judgement} {
		if _, has := body.Format.Schema.Properties[kind]; has {
			order.Kind = kind
		}
	}
	return order, nil
}
