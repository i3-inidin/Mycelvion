// The operations on test runs, and the simulator for K06 (K08 LLD 4).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// runID returns the test run that a request is about.
func runID(request *server.Request) wire.ID {
	return wire.ID(request.Path["testrun"])
}

// startTestRun tests a draft.
func (a *Answers) startTestRun(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted runs.Wanted
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	by := person(request.Call.Token)
	return a.change(ctx, request, http.StatusAccepted, func(book revalidations.Book) (any, error) {
		return a.Runs.Start(ctx, book, by, draftID(request), wanted)
	})
}

// listTestRuns answers with a page of the runs of a draft.
func (a *Answers) listTestRuns(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	return found(a.Runs.List(ctx, draftID(request), wire.ID(request.Query.Get("before")), limit))
}

// getTestRun answers with one run.
func (a *Answers) getTestRun(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return found(a.Runs.Run(ctx, runID(request)))
}

// stopTestRun ends a run without a verdict.
func (a *Answers) stopTestRun(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return a.change(ctx, request, http.StatusOK, func(book revalidations.Book) (any, error) {
		return a.Runs.Stop(ctx, book, runID(request))
	})
}

// getCaseResult answers with what the agent did in one case.
func (a *Answers) getCaseResult(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return found(a.Runs.Case(ctx, runID(request), request.Path["case"]))
}

// reviewCase keeps what a person decides about a case that K08 cannot decide.
func (a *Answers) reviewCase(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var said runs.Decision
	if err := request.Decode(&said); err != nil {
		return nil, err
	}
	by, about := person(request.Call.Token), runs.CaseOf{Run: runID(request), Case: request.Path["case"]}
	return a.change(ctx, request, http.StatusOK, func(book revalidations.Book) (any, error) {
		return a.Runs.Decide(ctx, book, by, about, said)
	})
}

// publishDraft registers a draft as a version in K04.
func (a *Answers) publishDraft(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted runs.Publication
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	key := request.Header.Get("Idempotency-Key")
	return a.change(ctx, request, http.StatusCreated, func(book revalidations.Book) (any, error) {
		return a.Runs.Publish(ctx, book, key, draftID(request), wanted)
	})
}

// callSimulatedTool answers the call of a tool in a test. The token of a person was checked against what K02
// has cut off; K06 has none, so the unit has to look whether it knows that at all.
func (a *Answers) callSimulatedTool(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.current(ctx); err != nil {
		return nil, err
	}
	var asked runs.Asked
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	return found(a.Simulator.Answer(ctx, asked))
}
