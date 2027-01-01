package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// node plays the node of K14.
type node struct {
	mu      sync.Mutex
	state   halts.State
	fault   error
	changed chan struct{}
}

func (n *node) State() (halts.State, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.state, n.fault
}

func (n *node) current() error {
	_, err := n.State()
	return err
}

func (n *node) Changed() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.changed
}

// set changes what the node knows. Every version halts one tool.
func (n *node) set(version int64, tool string, fault error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.state = halts.State{Version: version, Issued: wire.Now(), EvidenceChain: "ok", Halts: []halts.CurrentHalt{{
		ID: wire.NewID(), Scope: halts.Tool, Target: tool, Effect: halts.Stop, Reason: halts.Reason{Code: "test"},
		State: halts.Active, Created: wire.Now(),
	}}}
	n.fault = fault
	close(n.changed)
	n.changed = make(chan struct{})
}

// serve starts the interface of a node and returns the client of a component.
func serve(t *testing.T) (*node, *client.Client) {
	t.Helper()
	t.Parallel()
	played := &node{changed: make(chan struct{})}
	played.set(7, "mail-gateway", nil)
	installation := servicetest.New(t)
	handler, err := server.New(server.Settings{
		Catalogue: Catalogue, Provided: []server.Provided{New(played, nil).Provided()}, Verifier: &callctx.Verifier{},
		Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	address := installation.Listen("k14", true, SendOn(handler, played.current))
	return played, installation.Client("k09", halt.Provider(address), nil)
}

func TestState(t *testing.T) {
	played, calls := serve(t)
	ask := func(known string) (*client.Output, halt.State, error) {
		var state halt.State
		header := http.Header{}
		if known != "" {
			header.Set("If-None-Match", known)
		}
		output, err := calls.Call(servicetest.Run(t), "getState", client.Input{Header: header}, &state)
		return output, state, err
	}
	first, state, err := ask("")
	if err != nil || state.Version != 7 || len(state.Halts) != 1 || first.Header.Get("ETag") != `"7"` {
		t.Fatalf("state %+v with %v, %v", state, first, err)
	}
	for known, status := range map[string]int{
		`"7"`: http.StatusNotModified, `"6", W/"7"`: http.StatusNotModified, `"6"`: http.StatusOK,
	} {
		if answer, _, err := ask(known); err != nil || answer.Status != status {
			t.Errorf("whoever knows %s gets %+v, %v", known, answer, err)
		}
	}
	played.set(8, "mail-gateway", errors.New("no majority"))
	_, _, err = ask("")
	if received, refused := client.Received(err); !refused || received.Code != "k14.halted.no_majority" {
		t.Errorf("without a majority: %v", err)
	}
}

// A stream begins with the state, tells every change and that the last one still counts, and ends
// when the node cannot confirm it any more.
func TestStream(t *testing.T) {
	played, calls := serve(t)
	var names []string
	var ended time.Time
	listen := func(name string, _ []byte) error {
		names = append(names, name)
		switch len(names) {
		case 1:
			played.set(8, "crm-gateway", nil)
		case 3:
			ended = time.Now()
			played.set(9, "crm-gateway", errors.New("no majority"))
		}
		return nil
	}
	err := calls.Watch(servicetest.Run(t), "streamState", client.Input{}, time.Minute, listen)
	if !slices.Equal(names, []string{"state", "state", "keepalive"}) {
		t.Errorf("events %v, then %v", names, err)
	}
	// The time counts from the last confirmation, which came shortly before the loss.
	if lasted := time.Since(ended); lasted < patience-look || lasted > patience+3*time.Second {
		t.Errorf("the stream went on for %s without a confirmation", lasted)
	}
	err = calls.Watch(servicetest.Run(t), "streamState", client.Input{}, time.Minute, listen)
	if received, refused := client.Received(err); !refused || received.Code != "k14.halted.no_majority" {
		t.Errorf("a new stream without a majority: %v", err)
	}
}

// Callers keep their connection to a node until the node cannot vouch for the halts. Then their next
// call takes a new one, which can lead to another node.
func TestSendOn(t *testing.T) {
	played, calls := serve(t)
	ask := func() (connection string, err error) {
		ctx := httptrace.WithClientTrace(servicetest.Run(t), &httptrace.ClientTrace{
			GotConn: func(got httptrace.GotConnInfo) { connection = got.Conn.LocalAddr().String() },
		})
		_, err = calls.Call(ctx, "getState", client.Input{}, new(halt.State))
		return connection, err
	}
	first, err := ask()
	if err != nil {
		t.Fatal(err)
	}
	if second, err := ask(); err != nil || second != first {
		t.Errorf("a caller comes over %s and then over %s, %v", first, second, err)
	}
	played.set(8, "mail-gateway", errors.New("no majority"))
	if last, err := ask(); err == nil || last != first {
		t.Errorf("without a majority over %s: %v", last, err)
	}
	within(t, 5*time.Second, "a new connection", func() bool {
		next, _ := ask()
		return next != "" && next != first
	})
}

// Components follow the state with the library that all of them have.
func TestFollower(t *testing.T) {
	played, calls := serve(t)
	follower := halt.NewFollower(calls, servicetest.Catalogue(t, "k09"), false, slog.New(slog.DiscardHandler))
	go func() { _ = follower.Run(t.Context()) }()
	halted := func(tool string) bool {
		return follower.Current() == nil &&
			follower.CheckUse(callctx.NewCall("answer"), halt.Use{Scope: halt.Tool, Target: tool}) != nil
	}
	within(t, 5*time.Second, "the first state", func() bool { return halted("mail-gateway") })
	played.set(8, "crm-gateway", nil)
	within(t, 2*time.Second, "the change", func() bool { return halted("crm-gateway") && !halted("mail-gateway") })
}

// within waits until something holds.
func within(t *testing.T, limit time.Duration, what string, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if holds() {
			return
		}
	}
	t.Errorf("%s did not arrive within %s", what, limit)
}
