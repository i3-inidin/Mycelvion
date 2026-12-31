// Package experience asks K12 how a person likes answers to be written, and tells it what the person wants to be
// remembered and thinks of an answer (contract k12.experience.v1). Every call carries the token of the person:
// nobody else can open their memory (I-13).
package experience

import (
	"context"
	_ "embed"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

const (
	// The purposes of the calls (K05 LLD 4).
	remembering = "personal-memory"
	learning    = "learn"
	// timeout bounds a call. An answer waits much less for preferences.
	timeout = 5 * time.Second

	// task is what the preferences are for.
	task = "answer"
	// general is the level of what a person has said about everything, wish the kind of entry that is about
	// form.
	general = "user_general"
	wish    = "preference"
)

//go:embed generated/k12.experience.v1.json
var contractText []byte

// Contract is the interface of K12.
var Contract = contract.MustLoad(contractText)

// Provider describes K12 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k12", Address: address, Contract: Contract, Timeout: timeout}
}

// Memory is K12. It implements preferences.Memory and api.Learner.
type Memory struct {
	calls     *client.Client
	catalogue *problem.Catalogue
}

// New returns K12 behind a client for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue) *Memory {
	return &Memory{calls, catalogue}
}

// Preferences implements preferences.Memory. K12 can know more than what was asked for; facts and procedures
// have no place in an answer, because they are no source.
func (m *Memory) Preferences(ctx context.Context) ([]preferences.Preference, error) {
	ctx, cancel := within(ctx, remembering)
	defer cancel()
	var known struct {
		Completeness string   `json:"completeness"`
		Missing      []absent `json:"missing"`
		Entries      []struct {
			ID    wire.ID `json:"id"`
			Level string  `json:"level"`
			Kind  string  `json:"kind"`
			Text  string  `json:"text"`
		} `json:"entries"`
	}
	input := client.Input{Body: map[string]any{"task": task, "levels": []string{general}}}
	if _, err := m.calls.Call(ctx, "recall", input, &known); err != nil {
		return nil, err
	}
	if known.Completeness != "complete" {
		// It was asked for one level, so there is nothing that it could look up.
		return nil, m.closed(known.Missing)
	}
	var found []preferences.Preference
	for _, each := range known.Entries {
		if each.Level == general && each.Kind == wish {
			found = append(found, preferences.Preference{ID: each.ID, Text: each.Text})
		}
	}
	return found, nil
}

// Remember implements preferences.Memory. K12 stores every instruction as a preference.
func (m *Memory) Remember(ctx context.Context, key, text string) (wire.ID, error) {
	ctx, cancel := within(ctx, remembering)
	defer cancel()
	var entry struct {
		ID wire.ID `json:"id"`
	}
	_, err := m.calls.Call(ctx, "addInstruction", client.Input{
		Header: http.Header{"Idempotency-Key": {key}}, Body: map[string]string{"text": text, "level": general},
	}, &entry)
	if received, answered := client.Received(err); answered && received.HasReason("conflict.full") {
		return "", preferences.ErrFull
	}
	return entry.ID, err
}

// absent is what K12 says about a level that it could not look up.
type absent struct {
	Code string `json:"code"`
}

// closed says why nobody knows the preferences although K12 has answered.
func (m *Memory) closed(missing []absent) error {
	if len(missing) == 0 {
		return m.catalogue.New("internal.bad_response",
			problem.WithDetail("K12 does not say what it could not look up"))
	}
	return m.catalogue.New("unavailable.provider",
		problem.Via("k12", "recall", &problem.Problem{Code: missing[0].Code}))
}

// feedback is the body of addFeedback in the contract.
type feedback struct {
	Class      string    `json:"class"`
	Answer     wire.ID   `json:"answer"`
	Correction string    `json:"correction,omitzero"`
	Used       []wire.ID `json:"entries_used,omitempty"`
}

// Learn implements api.Learner.
func (m *Memory) Learn(ctx context.Context, rated rating.Rated, given rating.Rating) error {
	ctx, cancel := within(ctx, learning)
	defer cancel()
	_, err := m.calls.Call(ctx, "addFeedback", client.Input{
		Path:   map[string]string{"run": string(rated.Run)},
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body:   feedback{given.Class, given.Answer, given.Correction, rated.Preferences},
	}, nil)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		// K12 knows the run from the record about it, which can still be on its way. That is not the fault of
		// the person, and no defect here.
		return m.catalogue.New("unavailable.provider", problem.Via("k12", "addFeedback", received))
	}
	return err
}

// within returns the context of a call for the person whose request led here, with its own purpose.
func within(ctx context.Context, purpose string) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	return callctx.With(ctx, call)
}
