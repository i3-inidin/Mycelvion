// Package checks calls the units of a running stand as other components do, and reports everything
// that is not as the design says. It knows no component: what a unit has to answer follows from the
// contracts and from the state of the trust kernel.
package checks

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// until repeats a look at the stand until it finds nothing wrong, or until the time for that is over. It
// returns what the last look has found.
func until(ctx context.Context, wait time.Duration, look func() error) error {
	for end := time.Now().Add(wait); ; {
		err := look()
		if err == nil || time.Now().After(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// patiently repeats a call as long as a unit says that it halts, or that something it needs is missing. Every other
// refusal is an answer and ends it at once.
func patiently(ctx context.Context, wait time.Duration, call func() error) error {
	var answer error
	err := until(ctx, wait, func() error {
		err := call()
		if err != nil && !proper(err, false) {
			answer = err
			return nil
		}
		return err
	})
	return errors.Join(answer, err)
}

// Names returns every name a caller can have in a contract. The stand gives certificates to those
// that have no unit yet, so that the checks can call as them.
func Names() []string {
	names := []string{"k01-front", "k01-voice", "k09-connector-files", "k11-adapter-files", "k18-installer"}
	for number := range 21 {
		names = append(names, fmt.Sprintf("k%02d", number+1))
	}
	return names
}

// judge looks at the answer of a unit and says what is wrong with it. Allowed says whether the
// contract names the caller; there is no refusal when the unit did what was asked. A program that is not
// ours has no operation.
type judge func(operation *contract.Operation, allowed bool, refusal *problem.Problem) error

// round is one call of every operation as every caller.
type round struct {
	stand *containers.Stand
	units *installation.Installation
	// tokens returns the source of tokens for a caller, for the operations that need one.
	tokens func(caller string) client.Tokens
	judge  judge
	// person, unless it is empty, is somebody behind a second call of every operation that takes calls with
	// and without a token.
	person wire.Pseudonym

	mu     sync.Mutex
	calls  int
	faults []error
}

// peer is a caller with its connections to one unit.
type peer struct {
	transport *http.Transport
	catalogue *problem.Catalogue
}

// run calls the given units, all at the same time, and returns all faults together.
func (r *round) run(ctx context.Context, units []installation.Unit) error {
	var group sync.WaitGroup
	for _, unit := range units {
		group.Go(func() { r.unit(ctx, unit) })
	}
	group.Wait()
	fmt.Printf("%d calls to %d units, %d faults\n", r.calls, len(units), len(r.faults))
	if r.calls == 0 {
		return errors.New("nothing was called")
	}
	return errors.Join(r.faults...)
}

// done counts a call and keeps its fault, if there is one.
func (r *round) done(unit installation.Unit, what string, fault error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if fault != nil {
		r.faults = append(r.faults, fmt.Errorf("%s, %s: %w", unit.Name, what, fault))
	}
}

// edge is one operation of a unit with somebody who calls it.
type edge struct {
	unit      installation.Unit
	operation *contract.Operation
	caller    string
	// person is somebody behind a call that needs nobody, or empty.
	person wire.Pseudonym
}

// String names the call.
func (e edge) String() string {
	name := e.operation.ID + " as " + e.caller
	if e.person != "" {
		name += " for a person"
	}
	return name
}

// edges returns all calls of a unit inside the installation: every operation as every component that may
// call it, and as one that may not.
func (r *round) edges(unit installation.Unit) []edge {
	var edges []edge
	for _, provided := range r.contracts(unit) {
		for _, operation := range provided.Operations() {
			if operation.Callers() == contract.External || unit.Door != "" && fromOutside(operation) {
				continue
			}
			for _, caller := range r.callers(unit, operation) {
				edges = append(edges, edge{unit, operation, caller, ""})
				if r.person != "" && operation.Callers() == contract.ComponentOrPerson {
					edges = append(edges, edge{unit, operation, caller, r.person})
				}
			}
		}
	}
	return edges
}

// unit makes all calls of one unit, over one connection for each caller. If the unit has an outer door, it
// also calls there what is meant for callers from outside.
func (r *round) unit(ctx context.Context, unit installation.Unit) {
	if unit.Program != nil {
		r.program(ctx, unit)
	}
	if unit.Door != "" {
		r.door(ctx, unit)
	}
	peers := map[string]*peer{}
	defer func() {
		for _, each := range peers {
			each.transport.CloseIdleConnections()
		}
	}()
	for _, each := range r.edges(unit) {
		if peers[each.caller] == nil {
			made, err := r.peer(ctx, unit, each.caller)
			if err != nil {
				r.done(unit, each.String(), err)
				continue
			}
			peers[each.caller] = made
		}
		r.done(unit, each.String(), r.call(ctx, each, peers[each.caller]))
	}
}

// program sends a request to a program that is not ours, as a component that does not use it. What
// the program answers its users is no contract of ours. If the program calls others or has a database,
// nobody else may find the way that its companion gives it.
func (r *round) program(ctx context.Context, unit installation.Unit) {
	if len(r.units.Reaches(unit)) > 0 {
		r.done(unit, "a call with its certificate", shut(ctx, r.stand.Outbound(unit.Workload)))
	}
	if unit.Keeper != "" {
		r.done(unit, "a connection to its database", shut(ctx, r.stand.Lent(unit.Workload)))
	}
	users := r.units.Users(unit.Workload)
	names := slices.DeleteFunc(Names(), func(name string) bool { return slices.Contains(users, name) })
	if len(names) == 0 {
		r.done(unit, "a request of a stranger", errors.New("every component uses the program"))
		return
	}
	refusal, err := r.request(ctx, unit, names[0])
	if err == nil {
		err = r.judge(nil, false, refusal)
	}
	r.done(unit, "a request as "+names[0], err)
}

// shut checks that the machine at an address is there and lets nobody in.
func shut(ctx context.Context, address string) error {
	connection, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", address)
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return nil
	case err != nil:
		return err
	}
	return errors.Join(errors.New("everyone finds a way that only the program should have"), connection.Close())
}

// request sends a plain request and returns the problem in its answer. Any other answer is an error.
func (r *round) request(ctx context.Context, unit installation.Unit, caller string) (*problem.Problem, error) {
	as, err := r.peer(ctx, unit, caller)
	if err != nil {
		return nil, err
	}
	defer as.transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.stand.Address(unit.Workload), nil)
	if err != nil {
		return nil, err
	}
	response, err := as.transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	return problem.Read(response)
}

// allows reports whether a caller may use an operation.
func allows(operation *contract.Operation, caller string) bool {
	return operation.Callers() == contract.Anonymous || operation.AllowsCaller(caller)
}

// callers returns every name that may call an operation, and one that may not. Of an operation that
// everybody may call, one is enough.
func (r *round) callers(unit installation.Unit, operation *contract.Operation) []string {
	names := Names()
	for _, each := range r.units.Units {
		names = append(names, each.Workload)
	}
	slices.Sort(names)
	var chosen []string
	stranger := false
	for _, name := range slices.Compact(names) {
		switch {
		case name == unit.Workload || name == containers.Authority:
		case operation.Callers() == contract.Anonymous:
			return []string{name}
		case allows(operation, name):
			chosen = append(chosen, name)
		case !stranger:
			chosen, stranger = append(chosen, name), true
		}
	}
	return chosen
}

// peer lets the stand act as a caller of a unit.
func (r *round) peer(ctx context.Context, unit installation.Unit, caller string) (*peer, error) {
	own, err := r.stand.Identity(ctx, caller)
	if err != nil {
		return nil, err
	}
	component, _, _ := strings.Cut(caller, "-")
	return &peer{transport: own.Transport(unit.Workload), catalogue: problem.Shared(component)}, nil
}

// call makes one call and judges the answer.
func (r *round) call(ctx context.Context, each edge, as *peer) error {
	calls := client.New(client.Provider{
		Workload: each.unit.Workload, Address: r.stand.Address(each.unit.Workload), Contract: each.operation.Contract(),
	}, as.transport, as.catalogue, r.tokens(each.caller))
	call := callctx.NewCall("operations")
	if each.person != "" {
		call.Token = &callctx.Token{Subject: each.person}
	}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	began := time.Now()
	refusal, err := trial.Call(ctx, calls, each.operation)
	if err == nil {
		err = r.judge(each.operation, allows(each.operation, each.caller), refusal)
	}
	return blamed(err, each.unit.Name+", "+each.String(), call, began)
}
