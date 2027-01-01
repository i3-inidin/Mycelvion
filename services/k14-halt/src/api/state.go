// The state for all components: once, or as a stream with every change (K14 LLD 3.1).

package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

const (
	// beat is the time between two keep-alives.
	beat = 5 * time.Second
	// look is the time after which a stream looks for a confirmation without a change.
	look = time.Second
	// patience is how long a stream stays open while this node cannot confirm the state, so that the
	// election of a new leader disturbs nobody.
	patience = 8 * time.Second
)

// Node is the node of K14 on which this unit runs.
type Node interface {
	// State returns the halts in force, or why this node cannot vouch for them.
	State() (halts.State, error)
	// Changed returns a channel that is closed with the next change.
	Changed() <-chan struct{}
}

// Service answers the operations of k14.halt.v1.
type Service struct {
	node   Node
	people *orders.Service
}

// New returns the service of a node: its state for components, and what people do with halts.
func New(node Node, people *orders.Service) *Service {
	return &Service{node: node, people: people}
}

// Provided returns the contract with its operations.
func (s *Service) Provided() server.Provided {
	return server.Provided{Contract: Halt, Handlers: server.Handlers{
		"getState":       s.getState,
		"streamState":    s.streamState,
		"listHalts":      s.listHalts,
		"listHaltScopes": s.listHaltScopes,
		"getHalt":        s.getHalt,
		"orderHalt":      s.orderHalt,
		"confirmHalt":    s.confirmHalt,
		"releaseHalt":    s.releaseHalt,
	}}
}

// keepAlive is the message that a state still counts.
type keepAlive struct {
	Version int64          `json:"version"`
	Issued  wire.Timestamp `json:"issued"`
}

// getState returns the state, or that the caller already has it.
func (s *Service) getState(_ context.Context, request *server.Request) (*server.Answer, error) {
	state, err := s.current()
	if err != nil {
		return nil, err
	}
	tag := strconv.Quote(strconv.FormatInt(state.Version, 10))
	answer := server.JSON(http.StatusOK, state)
	for known := range strings.SplitSeq(request.Header.Get("If-None-Match"), ",") {
		if strings.TrimPrefix(strings.TrimSpace(known), "W/") == tag {
			answer = server.Empty(http.StatusNotModified)
		}
	}
	return answer.WithHeader("ETag", tag), nil
}

// current returns the state as an answer of this component.
func (s *Service) current() (halts.State, error) {
	state, err := s.node.State()
	if err != nil {
		return halts.State{}, Catalogue.New("halted.no_majority", problem.WithCause(err))
	}
	return state, nil
}

// streamState opens a stream only where there is something to say.
func (s *Service) streamState(context.Context, *server.Request) (*server.Answer, error) {
	if _, err := s.current(); err != nil {
		return nil, err
	}
	return server.Stream(s.follow), nil
}

// follow serves one stream until the caller, the unit or the node ends it.
func (s *Service) follow(events *server.Events) error {
	tick := time.NewTicker(look)
	defer tick.Stop()
	stream := &sender{events: events, confirmed: time.Now()}
	for {
		changed := s.node.Changed()
		if err := stream.send(s.node.State()); err != nil {
			return err
		}
		select {
		case <-events.Context().Done():
			return nil
		case <-changed:
		case <-tick.C:
		}
	}
}

// sender knows what a stream has said last.
type sender struct {
	events  *server.Events
	version int64
	sent    time.Time
	// confirmed is when this node could vouch for the state last.
	confirmed time.Time
}

// send says what there is to say: a new state, or from time to time that the last one still counts.
// What this node cannot confirm it does not send, and after a while it ends the stream, so that the
// caller asks another node.
func (s *sender) send(state halts.State, fault error) error {
	now := time.Now()
	if fault != nil {
		if now.Sub(s.confirmed) > patience {
			return fault
		}
		return nil
	}
	s.confirmed = now
	switch {
	case state.Version != s.version:
		s.version, s.sent = state.Version, now
		return s.events.Send("state", state)
	case now.Sub(s.sent) >= beat:
		s.sent = now
		return s.events.Send("keepalive", keepAlive{state.Version, state.Issued})
	}
	return nil
}
