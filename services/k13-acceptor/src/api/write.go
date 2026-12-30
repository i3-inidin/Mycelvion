// Writing entries, and the entries K13 writes about its own refusals.

package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

const (
	// refusalType is the type of the entry that says why a call was refused.
	refusalType = "system.refused"
	// refusalLimit is the time every component waits for a confirmation (K13 LLD 3.2).
	refusalLimit = 2 * time.Second
)

// API answers the operations of the acceptor.
type API struct {
	own   identity.Name
	epoch uint64
	rules *intake.Rules
	chain *chain.Chain
}

// New returns the answers of a unit with this name about the chain of an epoch.
func New(own identity.Name, epoch uint64, rules *intake.Rules, entries *chain.Chain) *API {
	return &API{own, epoch, rules, entries}
}

// Provided returns the contract with the operations that are built.
func (a *API) Provided() server.Provided {
	return server.Provided{Contract: Evidence, Handlers: server.Handlers{
		"writeEntry": a.writeEntry, "writeBatch": a.writeBatch,
		"getEntry": a.getEntry, "searchEntries": a.searchEntries,
		"treeHead": a.treeHead, "inclusionProof": a.inclusionProof, "consistencyProof": a.consistencyProof,
		"health": a.health,
	}}
}

// acceptance confirms an entry (Acceptance in the contract).
type acceptance struct {
	Sequence uint64         `json:"sequence"`
	Leaf     wire.Hash      `json:"leaf"`
	Time     wire.Timestamp `json:"time"`
}

// writeEntry takes one entry.
func (a *API) writeEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var submission intake.Submission
	if err := decode(request, &submission); err != nil {
		return nil, err
	}
	submission.Key = request.Header.Get("Idempotency-Key")
	accepted, err := a.take(ctx, request.Call, []intake.Submission{submission})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, accepted[0]), nil
}

// writeBatch takes several entries, all or none.
func (a *API) writeBatch(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var batch struct {
		Entries []struct {
			Key   string            `json:"idempotency_key"`
			Entry intake.Submission `json:"entry"`
		} `json:"entries"`
	}
	if err := decode(request, &batch); err != nil {
		return nil, err
	}
	submissions := make([]intake.Submission, len(batch.Entries))
	for index, each := range batch.Entries {
		submissions[index] = each.Entry
		submissions[index].Key = each.Key
	}
	accepted, err := a.take(ctx, request.Call, submissions)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, map[string]any{"acceptances": accepted}), nil
}

// Refused implements server.Recorder: K13 has no other evidence chain than its own, so it writes its
// refusals itself.
func (a *API) Refused(ctx context.Context, refusal server.Refusal) (wire.EvidenceRef, error) {
	ctx, cancel := context.WithTimeout(ctx, refusalLimit)
	defer cancel()
	fields, err := json.Marshal(struct {
		Operation string `json:"operation"`
		Caller    string `json:"caller,omitzero"`
		Code      string `json:"code"`
		Origin    string `json:"origin,omitzero"`
	}(refusal))
	if err != nil {
		return wire.EvidenceRef{}, fmt.Errorf("encode a refusal: %w", err)
	}
	call, _ := callctx.From(ctx)
	call.Caller = a.own.Component
	kind, _ := Types.EvidenceType(refusalType)
	accepted, err := a.take(ctx, call, []intake.Submission{{
		Key: string(wire.NewID()), Type: refusalType, Version: kind.Version, Fields: fields,
	}})
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return wire.EvidenceRef{}, Catalogue.New("halted.log", problem.WithCause(err))
	case err != nil:
		return wire.EvidenceRef{}, err
	}
	return wire.EvidenceRef{Sequence: accepted[0].Sequence, Hash: accepted[0].Leaf}, nil
}

// take checks entries, gives them to the chain and returns when all of them are durable.
func (a *API) take(
	ctx context.Context, call callctx.Call, submissions []intake.Submission,
) ([]acceptance, error) {
	caller, drafts := a.callerOf(call), make([]intake.Draft, len(submissions))
	for index, submission := range submissions {
		draft, err := a.rules.Check(caller, submission)
		if err != nil {
			return nil, explain(fmt.Errorf("entry %d of %d: %w", index+1, len(submissions), err))
		}
		drafts[index] = draft
	}
	places, err := a.chain.Write(ctx, drafts)
	if err != nil {
		return nil, explain(err)
	}
	accepted := make([]acceptance, len(places))
	for index, place := range places {
		accepted[index] = acceptance(place)
	}
	return accepted, nil
}

// callerOf returns who is behind a call. Area, principal and actor come from the verified token and
// from nowhere else.
func (a *API) callerOf(call callctx.Call) intake.Caller {
	source := identity.Name{Installation: a.own.Installation, Component: call.Caller}
	caller := intake.Caller{
		Workload: call.Caller, Source: source.String(), Purpose: call.Purpose, Run: call.Run,
	}
	if call.Token != nil {
		caller.Signed, caller.Area = true, call.Token.Area
		caller.Principal, caller.Actor = call.Token.Subject, call.Token.Acting()
	}
	return caller
}

// decode reads the body of a request. What passes the contract and still cannot be read, such as a
// number beyond every range, is a fault of the caller.
func decode(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request", problem.WithCause(err))
	}
	return nil
}

// explain returns the problem of the catalogue for an error of the domain. Only what the caller can
// correct goes into the detail; it names fields, never values.
func explain(err error) error {
	var halt *chain.Halt
	switch {
	case errors.As(err, &halt):
		return Catalogue.New("halted."+string(halt.Reason), problem.WithCause(err))
	case errors.Is(err, intake.ErrField):
		return Catalogue.New("invalid.field", problem.WithDetail(err.Error()), problem.WithCause(err))
	case errors.Is(err, entry.ErrTooLarge):
		return Catalogue.New("invalid.request", problem.WithDetail(err.Error()), problem.WithCause(err))
	case errors.Is(err, intake.ErrDenied):
		return Catalogue.New("forbidden.denied", problem.WithCause(err))
	case errors.Is(err, intake.ErrNotBuilt):
		return Catalogue.New("unavailable.not_built", problem.WithDetail(err.Error()), problem.WithCause(err))
	case errors.Is(err, chain.ErrConflict):
		return Catalogue.New("conflict.idempotency", problem.WithCause(err))
	case errors.Is(err, chain.ErrNotFound):
		return Catalogue.New("invalid.not_found", problem.WithCause(err))
	}
	return err
}
