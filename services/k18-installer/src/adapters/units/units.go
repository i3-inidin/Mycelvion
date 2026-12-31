// Package units looks whether every unit of an installation answers under its own name and is ready.
package units

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/authority"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

const (
	// patience is how long an address has to prove a name and to say how the unit is.
	patience = 10 * time.Second
	// atOnce is how many addresses are asked at the same time.
	atOnce = 32
)

// Look returns the look at all units of an installation, with the identity of the check.
func Look(own *identity.Identity, units []installation.Unit) readiness.Look {
	return func(ctx context.Context) readiness.ByItem {
		findings := make([]*readiness.Finding, len(units))
		turns := make(chan struct{}, atOnce)
		var underWay sync.WaitGroup
		for index, each := range units {
			underWay.Go(func() { findings[index] = look(ctx, own, each, turns) })
		}
		underWay.Wait()
		return readiness.ByItem{readiness.Units: together(findings)}
	}
}

// together returns the findings about single units, and one about all others.
func together(findings []*readiness.Finding) []readiness.Finding {
	var all []readiness.Finding
	for _, finding := range findings {
		if finding != nil {
			all = append(all, *finding)
		}
	}
	if ready := len(findings) - len(all); ready > 0 {
		text := fmt.Sprintf("Other units that have proved their names and are ready: %d.", ready)
		all = append(all, readiness.Right("", text))
	}
	return all
}

// look asks a unit at all its addresses, each when it is its turn. It returns nil if there is nothing to say
// about this unit alone.
func look(
	ctx context.Context, own *identity.Identity, each installation.Unit, turns chan struct{},
) *readiness.Finding {
	question := ask
	if each.Workload == authority.Workload {
		question = prove
	}
	failures := make([]error, len(each.Addresses))
	var underWay sync.WaitGroup
	for index, address := range each.Addresses {
		underWay.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			if err := question(ctx, own, each.Workload, address); err != nil {
				failures[index] = fmt.Errorf("%s: %w", address, err)
			}
		})
	}
	underWay.Wait()
	found := judge(ctx, each.Workload, failures)
	if found == nil && each.Workload == authority.Workload {
		return new(readiness.Right(each.Workload, "It has proved its name, and the check has a certificate from it."))
	}
	return found
}

// ask lets the unit at an address prove its name and say whether it is ready.
func ask(ctx context.Context, own *identity.Identity, workload string, address *url.URL) error {
	transport := own.Transport(workload)
	defer transport.CloseIdleConnections()
	calls := client.New(client.Provider{
		Workload: workload, Address: address.String(), Contract: unit.HealthContract, Timeout: patience,
	}, transport, problem.Shared("k18"), nil)
	var state unit.State
	if _, err := calls.Call(ctx, "getUnitHealth", client.Input{}, &state); err != nil {
		return err
	}
	if !state.Ready {
		return &notReady{state}
	}
	return nil
}

// prove lets K22 prove its name at an address. It has no operation for its health (K18 LLD 5.6): whoever has got
// a certificate has seen that it works.
func prove(ctx context.Context, own *identity.Identity, workload string, address *url.URL) error {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	dialer := tls.Dialer{Config: own.ClientTLS(workload)}
	connection, err := dialer.DialContext(ctx, "tcp", installation.Endpoint(address))
	if err != nil {
		return err
	}
	_ = connection.Close() // the name is proved already
	return nil
}

// judge says in plain words what the failures at the addresses of a unit mean. It returns nil if there are none.
func judge(ctx context.Context, workload string, failures []error) *readiness.Finding {
	cause := errors.Join(failures...)
	if cause == nil {
		return nil
	}
	for _, failure := range failures {
		if text := fault(ctx, failure); text != "" {
			return new(readiness.Wrong(workload, text, cause))
		}
	}
	text := "It has proved its name, but it did not say whether it is ready."
	if ctx.Err() != nil {
		text = "The time for the check was over before it had said whether it is ready."
	}
	return new(readiness.Unseen(workload, text, cause))
}
