// Package neighbourstest plays the components that K11 asks: K04, K16 and K19 before it decides, and the adapters
// of the tools. Each of them serves its real contract over real connections, takes only what the real one would
// take, and fails or answers too late when a test wants it to. Nothing here runs outside of tests.
package neighbourstest

import (
	"context"
	_ "embed"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	//go:embed generated/k16.errors.v1.json
	budgetErrors []byte
	//go:embed generated/k19.errors.v1.json
	tokenErrors []byte
)

// proof stands for the entry of another component in the evidence chain.
var proof = wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}

// neighbour is a component that a test lets fail.
type neighbour struct {
	// Address is where it listens.
	Address string

	t *testing.T
	// workload is the name in its certificate.
	workload  string
	catalogue *problem.Catalogue

	mu       sync.Mutex
	failures map[string]string
	delays   map[string]time.Duration
	asked    map[string]int
}

// newNeighbour returns a component with the errors it knows.
func newNeighbour(t *testing.T, catalogue *problem.Catalogue) neighbour {
	return neighbour{
		t: t, workload: catalogue.Component(), catalogue: catalogue,
		failures: map[string]string{}, delays: map[string]time.Duration{}, asked: map[string]int{},
	}
}

// serve lets the component listen. An operation without a handler answers that it is not built.
func (n *neighbour) serve(kernel *trusttest.Kernel, provided *contract.Contract, does server.Handlers) {
	n.Address = kernel.Serve(n.workload, server.Settings{
		Catalogue: n.catalogue, Verifier: kernel.Issuer.Verifier(n.workload),
		Provided: []server.Provided{{Contract: provided, Handlers: n.told(does)}},
	})
}

// told returns handlers that first do what the test has told the component.
func (n *neighbour) told(does server.Handlers) server.Handlers {
	made := server.Handlers{}
	for operation, handler := range does {
		made[operation] = func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			failure, delay := n.note(operation)
			switch failure {
			case "":
			case "forbidden.denied":
				// A denial of K03 is passed on with its entry.
				return nil, n.catalogue.New(failure, problem.WithEvidence(proof))
			default:
				return nil, n.catalogue.New(failure)
			}
			answer, err := handler(ctx, request)
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				// The caller gives up at the same moment, and an answer could still reach it before that.
				time.Sleep(min(delay, time.Second))
			}
			return answer, err
		}
	}
	return made
}

// note counts a call and returns what the test wants to happen to it.
func (n *neighbour) note(operation string) (failure string, delay time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked[operation]++
	return n.failures[operation], n.delays[operation]
}

// Fail lets an operation fail with a reason, e.g. halted.provider; an empty one ends that.
func (n *neighbour) Fail(operation, reason string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failures[operation] = reason
}

// Delay lets the answers of an operation come later. What the operation does has happened by then.
func (n *neighbour) Delay(operation string, by time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.delays[operation] = by
}

// Asked returns how often an operation was called.
func (n *neighbour) Asked(operation string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.asked[operation]
}
