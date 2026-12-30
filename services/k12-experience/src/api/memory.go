// Operations on the personal store: a person lists, adds, changes and deletes what is remembered for
// them (K12 LLD 2.3). It is always the store of the person in the token; no operation names another one.

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

// Rights asks K03 whether something is allowed; decision.Client does.
type Rights interface {
	Require(ctx context.Context, question decision.Question) error
}

// Stores opens personal stores with the token of their person; personal.Stores does.
type Stores interface {
	Entries(ctx context.Context, person wire.Pseudonym) ([]entries.Entry, error)
	Add(
		ctx context.Context, person wire.Pseudonym, area wire.Area, request string, said entries.Instruction,
	) (entries.Entry, error)
	Change(ctx context.Context, person wire.Pseudonym, id wire.ID, text string) (entries.Entry, error)
	Delete(ctx context.Context, person wire.Pseudonym, id wire.ID) error
}

// Memory is what the operations on the personal store work with.
type Memory struct {
	Rights Rights
	Stores Stores
}

// Personal returns the handlers for the personal store, and the one that recalls from it.
func Personal(memory Memory) server.Handlers {
	return server.Handlers{
		"recall": memory.recall, "listMyMemory": memory.list, "addInstruction": memory.add,
		"changeMyEntry": memory.change, "deleteMyEntry": memory.remove,
	}
}

// enter returns the person whose store a request is about, if K03 allows the action to them and to
// whoever acts for them. Its decision is the proof, so K12 writes no entry of its own.
func (m Memory) enter(ctx context.Context, request *server.Request, action string) (wire.Pseudonym, error) {
	person := request.Call.Token.Subject
	return person, m.Rights.Require(ctx, decision.Question{Action: action, Resource: decision.Resource{
		Type: "PersonalStore", ID: string(person), Attributes: map[string]any{"owner": person},
	}})
}

// list returns everything that is remembered for the person.
func (m Memory) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	person, err := m.enter(ctx, request, "personal.read")
	if err != nil {
		return nil, err
	}
	all, err := m.Stores.Entries(ctx, person)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, all), nil
}

// add keeps what the person wants to be remembered.
func (m Memory) add(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var said entries.Instruction
	if err := read(request, &said); err != nil {
		return nil, err
	}
	person, err := m.enter(ctx, request, "personal.write")
	if err != nil {
		return nil, err
	}
	added, err := m.Stores.Add(ctx, person, request.Call.Token.Area, key(request), said)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusCreated, added), nil
}

// change gives an entry another text. That an entry moves up to others is not built yet, and nobody is
// told that it would.
func (m Memory) change(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Text    string `json:"text"`
		ShareUp bool   `json:"share_up"`
	}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	person, err := m.enter(ctx, request, "personal.write")
	if err != nil {
		return nil, err
	}
	if wanted.ShareUp {
		return nil, Catalogue.New("unavailable.not_built")
	}
	changed, err := m.Stores.Change(ctx, person, wire.ID(request.Path["entry"]), wanted.Text)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, changed), nil
}

// remove deletes an entry.
func (m Memory) remove(ctx context.Context, request *server.Request) (*server.Answer, error) {
	person, err := m.enter(ctx, request, "personal.write")
	if err != nil {
		return nil, err
	}
	if err := m.Stores.Delete(ctx, person, wire.ID(request.Path["entry"])); err != nil {
		return nil, refusal(err)
	}
	return server.Empty(http.StatusNoContent), nil
}
