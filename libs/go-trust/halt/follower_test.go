// Tests of following the halt state over real connections.

package halt_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// follow starts a follower of k09 that ends with the test.
func follow(t *testing.T, installation *servicetest.Installation, address string) *halt.Follower {
	t.Helper()
	calls := installation.Client("k09", halt.Provider(address), nil)
	follower := halt.NewFollower(calls, servicetest.Catalogue(t, "k09"), false, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- follower.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("follower: %v", err)
		}
	})
	return follower
}

// eventually waits until a call gets the code; an empty code means that it may go on.
func eventually(t *testing.T, follower *halt.Follower, call callctx.Call, code string, uses ...halt.Use) {
	t.Helper()
	last := "nothing"
	for range 200 {
		halted := follower.CheckUse(call, uses...)
		if last = ""; halted != nil {
			last = halted.Code
		}
		if last == code {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the call gets %q, expected %q", last, code)
}

func TestHaltsReachTheFollowerAtOnce(t *testing.T) {
	kernel, call := trusttest.New(t), callctx.NewCall("operations")
	follower := follow(t, kernel.Installation, kernel.Halts.Address)
	eventually(t, follower, call, "")
	kernel.Halts.Set(halt.Halt{Scope: halt.Tool, Target: "mail"})
	eventually(t, follower, call, "k09.halted.halt", halt.Use{Scope: halt.Tool, Target: "mail"})
	eventually(t, follower, call, "")
	kernel.Halts.Set(halt.Halt{Scope: halt.Installation, Effect: halt.Stop})
	eventually(t, follower, call, "k09.halted.halt")
	if found, err := follower.InForce(); err != nil || len(found) != 1 || found[0].Scope != halt.Installation {
		t.Errorf("in force are %+v, %v", found, err)
	}
	kernel.Halts.Set()
	eventually(t, follower, call, "")
}

func TestStateIsPolledWithoutAStream(t *testing.T) {
	installation := servicetest.New(t)
	address := installation.Serve("k14", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k14"),
		Verifier:  &callctx.Verifier{Audience: "k14"},
		Provided: []server.Provided{{Contract: halt.Contract, Handlers: server.Handlers{
			"getState": func(context.Context, *server.Request) (*server.Answer, error) {
				return server.JSON(http.StatusOK, map[string]any{
					"version": 7, "issued": wire.Now(), "halts": []any{},
				}), nil
			},
		}}},
	})
	eventually(t, follow(t, installation, address), callctx.NewCall("operations"), "")
}

func TestSilentKillSwitchGivesNoState(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Halts.Silence()
	follower := follow(t, kernel.Installation, kernel.Halts.Address)
	time.Sleep(200 * time.Millisecond)
	halted := follower.Check(callctx.NewCall("operations"))
	if halted == nil || halted.Code != "k09.halted.halt_state" {
		t.Errorf("without a state the call gets %v", halted)
	}
	if found, err := follower.InForce(); err == nil {
		t.Errorf("without a state %+v is in force", found)
	}
	if follower.Current() == nil {
		t.Error("the unit would be ready without a halt state")
	}
}
