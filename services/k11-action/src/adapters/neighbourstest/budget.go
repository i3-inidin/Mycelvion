// K16: it has room for everything that a test does not exclude.

package neighbourstest

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/budget"
)

// lease is how long K16 holds the room for an action that nobody executes.
const lease = 5 * time.Minute

// Check is a question to K16.
type Check struct {
	Quantities map[string]int64 `json:"quantities"`
	Keys       struct {
		Recipients []string `json:"recipient"`
		Domains    []string `json:"recipient_domain"`
		Target     string   `json:"target"`
		Tool       string   `json:"tool"`
	} `json:"keys"`

	// Call says who asked, and for whom.
	Call callctx.Call `json:"-"`
}

// Budget is K16.
type Budget struct {
	neighbour

	exhausted []string
	checks    []Check
	held      []wire.ID
	counted   []wire.ID
}

// NewBudget starts K16.
func NewBudget(t *testing.T, kernel *trusttest.Kernel) *Budget {
	t.Helper()
	made := &Budget{neighbour: newNeighbour(t, problem.MustLoad("k16", budgetErrors))}
	made.serve(kernel, budget.Contract, server.Handlers{
		"checkLimits": made.checkLimits, "commit": made.commit, "release": made.release,
	})
	return made
}

// Exhaust leaves no room in some limits, and room in all others.
func (b *Budget) Exhaust(limits ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.exhausted = limits
}

// Checks returns the questions so far.
func (b *Budget) Checks() []Check {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.checks)
}

// Held returns the reservations of actions that nobody has said anything about.
func (b *Budget) Held() []wire.ID {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.held)
}

// Counted returns the reservations of actions that count.
func (b *Budget) Counted() []wire.ID {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.counted)
}

// checkLimits answers the operation of the same name.
func (b *Budget) checkLimits(_ context.Context, request *server.Request) (*server.Answer, error) {
	asked := Check{Call: request.Call}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.checks = append(b.checks, asked)
	var full []string
	for name := range asked.Quantities {
		if slices.Contains(b.exhausted, name) {
			full = append(full, name)
		}
	}
	if len(full) > 0 {
		return server.JSON(http.StatusOK, map[string]any{"result": "deny", "limits": full, "evidence": proof}), nil
	}
	made := wire.NewID()
	b.held = append(b.held, made)
	return server.JSON(http.StatusOK, map[string]any{
		"result": "allow", "evidence": proof, "reservation": reservation(made, "open"),
	}), nil
}

// commit answers the operation of the same name. The same commit again gets the same answer.
func (b *Budget) commit(_ context.Context, request *server.Request) (*server.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := wire.ID(request.Path["reservation"])
	if place := slices.Index(b.held, id); place >= 0 {
		b.held, b.counted = slices.Delete(b.held, place, place+1), append(b.counted, id)
	}
	if !slices.Contains(b.counted, id) {
		return nil, b.catalogue.New("forbidden.reservation")
	}
	return server.JSON(http.StatusOK, reservation(id, "committed")), nil
}

// release answers the operation of the same name.
func (b *Budget) release(_ context.Context, request *server.Request) (*server.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	place := slices.Index(b.held, wire.ID(request.Path["reservation"]))
	if place < 0 {
		return nil, b.catalogue.New("forbidden.reservation")
	}
	released := b.held[place]
	b.held = slices.Delete(b.held, place, place+1)
	return server.JSON(http.StatusOK, reservation(released, "released")), nil
}

// reservation describes a reservation as K16 does.
func reservation(id wire.ID, state string) map[string]any {
	return map[string]any{"id": id, "state": state, "expires": wire.At(time.Now().Add(lease))}
}
