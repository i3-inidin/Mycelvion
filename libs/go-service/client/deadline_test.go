// Tests of calls that take too long: provider and caller have the same end, and still the caller learns what
// has happened.

package client_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

func TestTimeThatRanOutIsNamed(t *testing.T) {
	const patience = 2 * time.Second
	for name, each := range map[string]struct {
		failure  string
		run      time.Duration
		isSilent bool
		code     string
	}{
		"a slow provider":                 {"", 0, false, "k05.unavailable.provider"},
		"slow evidence":                   {"halted.evidence", 0, false, "k05.halted.evidence"},
		"a run without time":              {"halted.evidence", patience * 3 / 4, false, "k05.unavailable.deadline"},
		"a silent provider":               {"halted.evidence", 0, true, "k05.halted.evidence"},
		"a run without time, and silence": {"halted.evidence", patience * 3 / 4, true, "k05.unavailable.deadline"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			installation, provided := servicetest.New(t), contract.MustLoad([]byte(testContract))
			records, end := make(chan server.Record, 1), make(chan struct{})
			work := func(ctx context.Context, _ *server.Request) (*server.Answer, error) {
				if each.isSilent {
					<-end
				}
				<-ctx.Done()
				return nil, ctx.Err()
			}
			calls := installation.Client("k05", client.Provider{
				Workload: "k09", Contract: provided, Failure: each.failure, Timeout: patience,
				Address: installation.Serve("k09", server.Settings{
					Catalogue: servicetest.Catalogue(t, "k09"), Verifier: &callctx.Verifier{},
					Provided: []server.Provided{{Contract: provided, Handlers: server.Handlers{"read": work}}},
					Observe:  func(record server.Record) { records <- record },
				}),
			}, nil)
			t.Cleanup(func() { close(end) })
			call := callctx.NewCall("operations")
			if each.run > 0 {
				call.Deadline = time.Now().Add(each.run)
			}
			ctx, cancel := callctx.With(t.Context(), call)
			defer cancel()
			_, err := calls.Call(ctx, "read", client.Input{}, nil)
			if code, _ := codeOf(t, err); code != each.code {
				t.Errorf("code %q, expected %q", code, each.code)
			}
			received, answered := client.Received(err)
			if each.isSilent {
				if answered {
					t.Errorf("the silent provider says %v", received)
				}
				return
			}
			if !answered || received.Code != "k09.unavailable.deadline" {
				t.Fatalf("the caller gets no answer of the provider: %v", err)
			}
			record := <-records
			if record.Code != received.Code || record.Status != http.StatusServiceUnavailable {
				t.Errorf("the provider has noted %q and status %d", record.Code, record.Status)
			}
		})
	}
}
