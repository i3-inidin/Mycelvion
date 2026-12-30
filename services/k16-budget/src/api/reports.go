// Reports about the usage of an area (K16 LLD 4 and 4.2; operation usageReport).

package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// UsageBook keeps what was used; postgres.Ledger does.
type UsageBook interface {
	// Usage returns the usage that a report is about, in the parts it needs.
	Usage(ctx context.Context, report reports.Report) ([]reports.Part, error)
}

// Reports returns the handler of reports.
func Reports(book UsageBook, rights Rights, rules reports.Rules, now func() time.Time) server.Handlers {
	answers := &reportAnswers{book, rights, rules, now}
	return server.Handlers{"usageReport": answers.usage}
}

// reportAnswers answers questions about usage.
type reportAnswers struct {
	book   UsageBook
	rights Rights
	rules  reports.Rules
	now    func() time.Time
}

// usageRow is UsageRow of the contract.
type usageRow struct {
	Key    string       `json:"key"`
	Merged bool         `json:"merged,omitzero"`
	Cost   money.Amount `json:"cost_cents"`
	Calls  int64        `json:"calls"`
	Input  int64        `json:"input_tokens"`
	Output int64        `json:"output_tokens"`
}

// usage answers usageReport.
func (a *reportAnswers) usage(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, readCosts, area); err != nil {
		return nil, err
	}
	report, err := a.about(area, request)
	if err != nil {
		return nil, err
	}
	parts, err := a.book.Usage(ctx, report)
	if err != nil {
		return nil, err
	}
	if report.By == reports.Focus {
		return exported(report, parts)
	}
	rows := []usageRow{}
	for _, row := range report.Rows(parts) {
		rows = append(rows, usageRow{row.Key, row.Merged, row.Cost, row.Calls, row.Input, row.Output})
	}
	return server.JSON(http.StatusOK, rows), nil
}

// about reads which report a request asks for.
func (a *reportAnswers) about(area wire.Area, request *server.Request) (reports.Report, error) {
	by, export := reports.Attribute(request.Query.Get("by")), request.Query.Get("format") == "focus-csv"
	if (by == "") != export {
		return reports.Report{}, Catalogue.New("invalid.request",
			problem.WithDetail("by is needed with json, and focus-csv takes none"))
	}
	if export {
		by = reports.Focus
	}
	from, err := wire.ParseTimestamp(request.Query.Get("from"))
	if err != nil {
		return reports.Report{}, Catalogue.New("invalid.request", problem.WithDetail(err.Error()))
	}
	to, err := wire.ParseTimestamp(request.Query.Get("to"))
	if err != nil {
		return reports.Report{}, Catalogue.New("invalid.request", problem.WithDetail(err.Error()))
	}
	report, err := a.rules.About(area, by, from.Time, to.Time, a.now())
	return report, refusal(err)
}

// exported answers with the FOCUS export.
func exported(report reports.Report, parts []reports.Part) (*server.Answer, error) {
	table, err := report.Table(parts)
	if err != nil {
		return nil, err
	}
	var text bytes.Buffer
	if err := csv.NewWriter(&text).WriteAll(table); err != nil {
		return nil, err
	}
	return &server.Answer{Status: http.StatusOK, Raw: text.Bytes(), MediaType: "text/csv; charset=utf-8"}, nil
}
