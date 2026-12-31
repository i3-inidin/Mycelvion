// Package standin has the components that K05 asks, as a test needs them: they keep their contracts, and
// the test chooses what they answer and how they fail. It is for tests only.
package standin

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Privacy stands in for K17 as far as it knows about legal holds. The requests of people come from the stand-in
// of libs/go-privacy, which needs an event transport.
type Privacy struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue

	mu      sync.Mutex
	failure string
	holds   map[wire.Pseudonym][]string
}

// StartPrivacy starts a K17 without any legal hold.
func StartPrivacy(t *testing.T, kernel *trusttest.Kernel) *Privacy {
	t.Helper()
	made := &Privacy{catalogue: servicetest.Catalogue(t, "k17"), holds: map[wire.Pseudonym][]string{}}
	made.Address = kernel.Serve("k17", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k17"),
		Provided: []server.Provided{{
			Contract: privacy.Contract, Handlers: server.Handlers{"checkLegalHolds": made.checkLegalHolds},
		}},
	})
	return made
}

// Hold puts what the holders have about a person under a legal hold; without holders the hold ends.
func (p *Privacy) Hold(person wire.Pseudonym, holders ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holds[person] = holders
}

// Fail lets every call fail with a reason such as unavailable.not_built; an empty one ends that.
func (p *Privacy) Fail(reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failure = reason
}

// checkLegalHolds answers the operation of the same name.
func (p *Privacy) checkLegalHolds(_ context.Context, request *server.Request) (*server.Answer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failure != "" {
		return nil, p.catalogue.New(p.failure)
	}
	if request.Call.Purpose != privacy.Purpose {
		return nil, p.catalogue.New("forbidden.denied")
	}
	active := []map[string]any{}
	if holders := p.holds[wire.Pseudonym(request.Query.Get("pseudonym"))]; len(holders) > 0 {
		active = append(active, map[string]any{"id": wire.NewID(), "holders": holders, "since": wire.Now()})
	}
	return server.JSON(http.StatusOK, active), nil
}
