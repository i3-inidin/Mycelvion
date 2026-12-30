// What K17 hands to a person who asks for their data (K16 LLD 4.3; operation exportUsage).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/records"
)

// Records has the usage records of people; postgres.Ledger does.
type Records interface {
	// Records returns a page of the records of a person: those that follow another one, or the first.
	// More says that others follow them.
	Records(ctx context.Context, person wire.Pseudonym, after wire.ID) (page []records.Record, more bool, err error)
}

// Requests knows the requests of people that K17 has sent; datarequests.Requests does.
type Requests interface {
	// Person returns whose data K17 may get with a request, or the error that refuses it.
	Person(ctx context.Context, request *server.Request) (wire.Pseudonym, error)
}

// Exports returns the handler that hands usage records over.
func Exports(kept Records, requests Requests) server.Handlers {
	return server.Handlers{
		"exportUsage": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			person, err := requests.Person(ctx, request)
			if err != nil {
				return nil, err
			}
			page, more, err := kept.Records(ctx, person, wire.ID(request.Query.Get("after")))
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, exportOf(page, more)), nil
		},
	}
}

// usageExport is UsageExport of the contract.
type usageExport struct {
	Records []usageRecord `json:"records"`
	Next    wire.ID       `json:"next,omitzero"`
}

// usageRecord is one of its records.
type usageRecord struct {
	ID     wire.ID        `json:"id"`
	Time   wire.Timestamp `json:"time"`
	Area   wire.Area      `json:"area"`
	Groups []string       `json:"groups"`
	Agent  string         `json:"agent,omitzero"`
	Task   string         `json:"task"`
	Model  string         `json:"model,omitzero"`
	Cost   money.Amount   `json:"cost_cents"`
	Input  int64          `json:"input_tokens"`
	Output int64          `json:"output_tokens"`
	Run    wire.ID        `json:"run"`
}

// exportOf returns a page of records in the form of the contract.
func exportOf(page []records.Record, more bool) usageExport {
	made := usageExport{Records: make([]usageRecord, len(page))}
	for index, each := range page {
		made.Records[index] = usageRecord{
			ID: each.ID, Time: wire.At(each.At), Area: each.Costs.Area, Groups: each.Costs.Groups,
			Agent: string(each.Costs.Agent), Task: each.Task, Model: each.Model, Cost: each.Cost,
			Input: each.Usage.Input, Output: each.Usage.Output, Run: each.Run,
		}
	}
	if more {
		made.Next = made.Records[len(page)-1].ID
	}
	return made
}
