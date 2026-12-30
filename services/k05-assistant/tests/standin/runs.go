// The run records of the stand-in for K12.

package standin

import (
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Part is one thing that has happened in a run.
type Part struct {
	Origin   string           `json:"origin"`
	Kind     string           `json:"kind"`
	Code     string           `json:"code"`
	Ref      string           `json:"ref"`
	Object   wire.ID          `json:"object"`
	Source   string           `json:"source"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Record is what came in about a run.
type Record struct {
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`
	Key     string         `json:"-"`

	Run   wire.ID   `json:"run"`
	Task  string    `json:"task"`
	Parts []Part    `json:"parts"`
	Used  []wire.ID `json:"entries_used"`
}

// Records returns what came in about runs so far.
func (e *Experience) Records() []Record {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.records)
}

// recordRun answers the operation of the same name.
func (e *Experience) recordRun(_ context.Context, request *server.Request) (*server.Answer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != "" {
		return nil, e.Errors.New(e.failure)
	}
	came := Record{
		Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose, Key: request.Header.Get("Idempotency-Key"),
	}
	if err := request.Decode(&came); err != nil {
		return nil, err
	}
	if came.Run != request.Call.Run {
		return nil, e.Errors.New("invalid.request")
	}
	e.records = append(e.records, came)
	return recorded(), nil
}

// recorded is the answer to everything that K12 has kept.
func recorded() *server.Answer {
	return server.JSON(http.StatusCreated, map[string]any{
		"evidence": wire.EvidenceRef{Sequence: 5, Hash: wire.SHA256([]byte("recorded"))},
	})
}
