// Package trusttest plays the trust kernel for the tests of a component. Every stand-in serves the
// real contract over real connections and checks what it gets, so a test finds faults against the
// contract; what a stand-in answers is up to the test. Nothing here runs outside of tests.
package trusttest

import (
	"context"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// Kernel is a test installation with stand-ins for the trust kernel.
type Kernel struct {
	*servicetest.Installation
	// Chain stands in for K13.
	Chain *Chain
	// Halts stands in for K14.
	Halts *Halts

	t *testing.T
}

// New starts the stand-ins; they end with the test.
func New(t *testing.T) *Kernel {
	t.Helper()
	kernel := &Kernel{Installation: servicetest.New(t), t: t}
	kernel.Chain = startChain(kernel)
	kernel.Halts = startHalts(kernel)
	return kernel
}

// serve starts a stand-in for a component and returns its address.
func (k *Kernel) serve(component string, provided *contract.Contract, handlers server.Handlers) string {
	k.t.Helper()
	return k.Serve(component, server.Settings{
		Catalogue: servicetest.Catalogue(k.t, component),
		Provided:  []server.Provided{{Contract: provided, Handlers: handlers}},
		Verifier: &callctx.Verifier{Audience: component, Keys: func(context.Context) (jose.KeySet, error) {
			return jose.KeySet{}, errors.New("the stand-in knows no tokens")
		}},
	})
}
