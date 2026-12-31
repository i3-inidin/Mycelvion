// What people tell the stand-in for K12 to remember.

package standin

import (
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Instruction is something to remember that came in.
type Instruction struct {
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`
	Key     string         `json:"-"`

	Text  string `json:"text"`
	Level string `json:"level"`
}

// Instructions returns what came in to be remembered so far.
func (e *Experience) Instructions() []Instruction {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.instructions)
}

// Entries returns the memory of a person, the newest entry first.
func (e *Experience) Entries(person wire.Pseudonym) []Entry {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.entries[person])
}

// addInstruction answers the operation of the same name. The person has the entry from then on.
func (e *Experience) addInstruction(_ context.Context, request *server.Request) (*server.Answer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != "" {
		return nil, e.Errors.New(e.failure)
	}
	came := Instruction{
		Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose, Key: request.Header.Get("Idempotency-Key"),
	}
	if err := request.Decode(&came); err != nil {
		return nil, err
	}
	e.instructions = append(e.instructions, came)
	entry := Preference(came.Text)
	entry.Level = came.Level
	e.entries[came.Subject] = append([]Entry{entry}, e.entries[came.Subject]...)
	return server.JSON(http.StatusCreated, entry), nil
}
