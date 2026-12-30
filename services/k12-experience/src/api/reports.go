// The report about the runs of an area, for whoever sets up its knowledge (K12 LLD 4.1).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

// Counts counts runs; postgres.Store does.
type Counts interface {
	Rows(
		ctx context.Context, area wire.Area, by string, period reports.Period, people int,
	) ([]reports.Row, error)
}

// Reporter is what the reports work with.
type Reporter struct {
	Rights Rights
	Counts Counts
	Least  reports.Least
}

// Reports returns the handler for reports.
func Reports(reporter Reporter) server.Handlers {
	return server.Handlers{"runsReport": reporter.runs}
}

// runs counts the runs of the area of the token. The answer has numbers only.
func (r Reporter) runs(ctx context.Context, request *server.Request) (*server.Answer, error) {
	report := reports.Report{
		By: request.Query.Get("by"), From: request.Query.Get("from"), To: request.Query.Get("to"),
	}
	period, err := reports.Days(report.From, report.To)
	if err != nil {
		return nil, refusal(err)
	}
	area := request.Call.Token.Area
	if err := r.Rights.Require(ctx, decision.Question{Action: "knowledge.manage", Resource: decision.Resource{
		Type: "KnowledgeScope", ID: "area/" + string(area), Attributes: map[string]any{"area": area},
	}}); err != nil {
		return nil, err
	}
	rows, err := r.Counts.Rows(ctx, area, report.By, period, r.Least.Enough())
	if err != nil {
		return nil, err
	}
	report.Fill(rows, r.Least)
	return server.JSON(http.StatusOK, report), nil
}
