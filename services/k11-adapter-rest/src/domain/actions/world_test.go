// The world of these tests: a guardian with its routes, and a K18 with one credential.

package actions_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"log/slog"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	used    = "0194b0a0-0000-7000-8000-000000000001"
	another = "0194b0a0-0000-7000-8000-000000000002"
	stored  = "Bearer one"

	// guide is what the guardian of an ERP system says about its requests.
	guide = `{
		"tool": {"id": "erp-payments", "versions": ["3.1.0", "3.2.0"]},
		"credential_header": "Authorization", "idempotency_header": "Idempotency-Key",
		"correlation_header": "X-Correlation-Id",
		"routes": [
			{"action": "file.write", "method": "POST", "path": "/folders/{$target}/files", "place": "location"},
			{
				"action": "payment.approve", "method": "PUT", "path": "/invoices/{invoice}/{version}",
				"target": "erp:one"
			},
			{"action": "payment.cancel", "method": "DELETE", "path": "/payments/{payment}", "target": "erp:one"}
		]
	}`
)

// world answers for everybody. It implements actions.Guardians and actions.Credentials.
type world struct {
	carrier *actions.Carrier
	routes  actions.Routes
	value   string
	answer  actions.Answer

	unguided, unknown, unsent error

	asked   int
	refs    []string
	sent    []actions.Request
	refused []string
}

// newWorld returns a world in which the tool does everything.
func newWorld(t *testing.T) *world {
	t.Helper()
	made := &world{value: stored, answer: actions.Answer{Kind: actions.Forwarded, Status: 201}}
	if err := json.Unmarshal([]byte(guide), &made.routes); err != nil {
		t.Fatal(err)
	}
	made.carrier = &actions.Carrier{
		Guardians: made, Credentials: made, Catalogue: api.Catalogue, Log: slog.New(slog.DiscardHandler),
		Owner: "k11-adapter-rest",
	}
	return made
}

func (w *world) Routes(context.Context, actions.Connection) (actions.Routes, error) {
	w.asked++
	return w.routes, w.unguided
}

func (w *world) Send(_ context.Context, _ actions.Connection, request actions.Request) (actions.Answer, error) {
	w.sent = append(w.sent, request)
	return w.answer, w.unsent
}

func (w *world) Value(_ context.Context, ref string) (string, error) {
	w.refs = append(w.refs, ref)
	return w.value, w.unknown
}

func (w *world) Refused(ref string) { w.refused = append(w.refused, ref) }

// note returns the action to write a note into the shared folder of a team.
func note() actions.Decided {
	return actions.Decided{
		Planned: actions.Planned{
			Connection: actions.Connection{
				Tool: "erp-payments", Version: "3.2.0", Endpoint: "https://k20:8444", Guardian: "k20",
				IdempotencyHeader: "idempotency-key", CorrelationField: "x-correlation-id",
			},
			Action: "file.write", Target: "files:team-notes", Resource: "team-notes",
			Parameters: actions.Parameters{
				"location": jsontext.Value(`"team-notes"`), "name": jsontext.Value(`"minutes.txt"`),
				"content": jsontext.Value(`"At noon."`), "overwrite": jsontext.Value(`false`),
			},
		},
		Token: "signed", Receipt: "receipt", Correlation: used, Key: "plan/3",
	}
}

// approval returns the action to approve an invoice.
func approval(invoice string) actions.Decided {
	made := note()
	made.Action, made.Target, made.Resource = "payment.approve", "erp:one", "company-01"
	made.Parameters = actions.Parameters{
		"invoice": jsontext.Value(invoice), "version": jsontext.Value(`2`), "amount": jsontext.Value(`12.50`),
	}
	return made
}

// codeOf returns the code of an error, and its text for the gateway.
func codeOf(err error) (code, detail string) {
	if failure, is := problem.As(err); is {
		return failure.Code, failure.Detail
	}
	return "", ""
}
