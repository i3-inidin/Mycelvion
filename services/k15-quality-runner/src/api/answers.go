// The answers to the four operations of k15.quality.v1 (K15 LLD 4.4).

package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

const (
	// readQuality and manageQuality are the actions of K03 on the quality runs of an area.
	readQuality, manageQuality = "quality.read", "quality.manage"
	// standardPage is the number of runs in a page when nobody asks for another one.
	standardPage = 50
)

// Rights asks K03 about the person behind the call; decision.Client does.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
}

// Records has the runs; postgres.Records does. What an area does not have is running.ErrUnknown.
type Records interface {
	Runs(ctx context.Context, wanted running.Page) ([]running.Run, error)
	Run(ctx context.Context, area wire.Area, id wire.ID) (running.Run, []judging.Verdict, error)
	Completed(ctx context.Context, area wire.Area, testSet string) (running.Run, error)
}

// Starter starts runs by hand; running.Runner does.
type Starter interface {
	Start(ctx context.Context, set testsets.Set) (running.Run, error)
}

// Answers answers the contract k15.quality.v1.
type Answers struct {
	records  Records
	starter  Starter
	rights   Rights
	settings running.Settings
}

// New returns the answers about the test sets of the settings.
func New(records Records, starter Starter, rights Rights, settings running.Settings) *Answers {
	return &Answers{records: records, starter: starter, rights: rights, settings: settings}
}

// Handlers returns the operations.
func (a *Answers) Handlers() server.Handlers {
	return server.Handlers{
		"listQualityRuns": a.listQualityRuns, "startQualityRun": a.startQualityRun,
		"getQualityRun": a.getQualityRun, "getTargets": a.getTargets,
	}
}

// may returns the area of a request when K03 allows the person an action there.
func (a *Answers) may(ctx context.Context, request *server.Request, action string) (wire.Area, error) {
	area := request.Call.Token.Area
	return area, a.rights.Require(ctx, decision.Question{Action: action, Resource: decision.Resource{
		Type: "QualityScope", ID: string(area), Attributes: map[string]any{"area": area},
	}})
}

// explain returns the error of the contract for an error of the domain, and any other as it is.
func explain(err error) error {
	switch {
	case errors.Is(err, running.ErrUnknown):
		return Catalogue.New("invalid.not_found", problem.WithCause(err))
	case errors.Is(err, running.ErrRunning):
		return Catalogue.New("conflict.running", problem.WithCause(err))
	default:
		return err
	}
}

// pageSize returns how many runs a page has. The contract has checked the number already.
func pageSize(query url.Values) (int, error) {
	if !query.Has("limit") {
		return standardPage, nil
	}
	return strconv.Atoi(query.Get("limit"))
}

// listQualityRuns answers with a page of runs.
func (a *Answers) listQualityRuns(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area, err := a.may(ctx, request, readQuality)
	if err != nil {
		return nil, err
	}
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	found, err := a.records.Runs(ctx, running.Page{
		Area: area, TestSet: request.Query.Get("test_set"), Before: wire.ID(request.Query.Get("before")), Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	shown := make([]qualityRun, len(found))
	for index, run := range found {
		shown[index] = shownRun(run)
	}
	return server.JSON(http.StatusOK, shown), nil
}

// getQualityRun answers with one run and what went wrong in it.
func (a *Answers) getQualityRun(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area, err := a.may(ctx, request, readQuality)
	if err != nil {
		return nil, err
	}
	run, verdicts, err := a.records.Run(ctx, area, wire.ID(request.Path["quality_run"]))
	if err != nil {
		return nil, explain(err)
	}
	shown := shownRun(run)
	if run.State == running.Completed {
		shown.Faults = faultsOf(verdicts)
	}
	return server.JSON(http.StatusOK, shown), nil
}

// startQualityRun starts a run by hand. It goes on after the answer.
func (a *Answers) startQualityRun(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area, err := a.may(ctx, request, manageQuality)
	if err != nil {
		return nil, err
	}
	var wanted struct {
		TestSet string `json:"test_set"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	for _, set := range a.setsOf(area) {
		if set.Name != wanted.TestSet {
			continue
		}
		run, err := a.starter.Start(ctx, set)
		if err != nil {
			return nil, explain(err)
		}
		return server.JSON(http.StatusAccepted, shownRun(run)), nil
	}
	return nil, explain(running.ErrUnknown)
}

// getTargets answers with the targets of all test sets of an area, as their last completed runs left them.
func (a *Answers) getTargets(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area, err := a.may(ctx, request, readQuality)
	if err != nil {
		return nil, err
	}
	shown, targets := []qualityTarget{}, judging.Targets(a.settings.Launched, time.Now())
	for _, set := range a.setsOf(area) {
		// Without a completed run there are targets, but no values.
		run, err := a.records.Completed(ctx, area, set.Name)
		if err != nil && !errors.Is(err, running.ErrUnknown) {
			return nil, err
		}
		for _, target := range targets {
			shown = append(shown, shownTarget(set.Name, target, run))
		}
	}
	return server.JSON(http.StatusOK, shown), nil
}

// setsOf returns the test sets of an area.
func (a *Answers) setsOf(area wire.Area) []testsets.Set {
	var sets []testsets.Set
	for _, set := range a.settings.Sets {
		if set.Area == string(area) {
			sets = append(sets, set)
		}
	}
	return sets
}
