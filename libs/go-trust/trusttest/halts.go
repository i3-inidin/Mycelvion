// Stand-in for K14: the halt state is what the test says.

package trusttest

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// keepAlive is the interval of K14's stream.
const keepAlive = 5 * time.Second

// Halts is a halt state without a cluster behind it.
type Halts struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	version   int64
	halts     []ordered
	changed   chan struct{}
	silent    bool
}

// ordered is a halt with the fields the contract demands and no caller needs.
type ordered struct {
	halt.Halt
	Reason map[string]string `json:"reason"`
}

// startHalts starts the stand-in without any halt.
func startHalts(kernel *Kernel) *Halts {
	kernel.t.Helper()
	halts := &Halts{
		catalogue: servicetest.Catalogue(kernel.t, "k14"), version: 1, halts: []ordered{}, changed: make(chan struct{}),
	}
	halts.Address = kernel.serve("k14", halt.Contract, halts.Handlers())
	return halts
}

// Handlers returns what answers for the halt state, for a test that plays the rest of K14 as well.
func (h *Halts) Handlers() server.Handlers {
	return server.Handlers{"getState": h.get, "streamState": h.stream}
}

// Set replaces all halts. Missing identifiers, effects, phases and times become a new halt that stops.
func (h *Halts) Set(halts ...halt.Halt) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.halts = make([]ordered, len(halts))
	for index, each := range halts {
		if each.ID == "" {
			each.ID = wire.NewID()
		}
		if each.Effect == "" {
			each.Effect = halt.Stop
		}
		if each.State == "" {
			each.State = halt.Active
		}
		if each.Created.IsZero() {
			each.Created = wire.Now()
		}
		h.halts[index] = ordered{each, map[string]string{"code": "test"}}
	}
	h.version++
	h.tell()
}

// Silence ends all streams and lets every further question fail, as when K14 has lost its majority.
func (h *Halts) Silence() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.silent = true
	h.tell()
}

// tell wakes the open streams. The caller holds the lock.
func (h *Halts) tell() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// current returns the state, a channel that closes with the next change, and whether K14 answers.
func (h *Halts) current() (map[string]any, <-chan struct{}, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]any{"version": h.version, "issued": wire.Now(), "halts": h.halts}, h.changed, !h.silent
}

// get answers with the state.
func (h *Halts) get(context.Context, *server.Request) (*server.Answer, error) {
	state, _, answers := h.current()
	if !answers {
		return nil, h.catalogue.New("halted.provider")
	}
	return server.JSON(http.StatusOK, state), nil
}

// stream sends the state at once and after every change.
func (h *Halts) stream(context.Context, *server.Request) (*server.Answer, error) {
	if _, _, answers := h.current(); !answers {
		return nil, h.catalogue.New("halted.provider")
	}
	return server.Stream(func(events *server.Events) error {
		alive := time.NewTicker(keepAlive)
		defer alive.Stop()
		for {
			state, changed, answers := h.current()
			if !answers {
				return nil
			}
			if err := events.Send("state", state); err != nil {
				return err
			}
			if err := h.wait(events, state["version"], changed, alive.C); err != nil || events.Context().Err() != nil {
				return err
			}
		}
	}), nil
}

// wait sends keep-alives until the state changes or the caller leaves.
func (h *Halts) wait(events *server.Events, version any, changed <-chan struct{}, alive <-chan time.Time) error {
	for {
		select {
		case <-changed:
			return nil
		case <-events.Context().Done():
			return nil
		case <-alive:
			if err := events.Send("keepalive", map[string]any{"version": version, "issued": wire.Now()}); err != nil {
				return err
			}
		}
	}
}
