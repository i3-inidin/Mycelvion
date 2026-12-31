// Package trusttest plays the trust kernel for the tests of a component. Every stand-in serves the
// real contract over real connections and checks what it gets, so a test finds faults against the
// contract; what a stand-in answers is up to the test. Nothing here runs outside of tests.
package trusttest

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// Kernel is a test installation with stand-ins for the trust kernel.
type Kernel struct {
	*servicetest.Installation
	// Issuer stands in for K02.
	Issuer *Issuer
	// Rules stands in for K03.
	Rules *Rules
	// Chain stands in for K13.
	Chain *Chain
	// Halts stands in for K14.
	Halts *Halts
	// Vault stands in for K18.
	Vault *Vault
	// Collector stands in for the collector of K15.
	Collector *servicetest.Collector

	t *testing.T
}

// New starts the stand-ins; they end with the test.
func New(t *testing.T) *Kernel {
	t.Helper()
	kernel := &Kernel{Installation: servicetest.New(t), t: t}
	kernel.Issuer = startIssuer(kernel)
	kernel.Rules = startRules(kernel)
	kernel.Chain = startChain(kernel)
	kernel.Halts = startHalts(kernel)
	kernel.Vault = startVault(kernel)
	kernel.Issuer.trust(kernel.Vault)
	kernel.Collector, _ = kernel.StartCollector()
	return kernel
}

// serve starts a stand-in for a component and returns its address. It takes the tokens of the
// Issuer, as the real component takes those of K02.
func (k *Kernel) serve(component string, provided *contract.Contract, handlers server.Handlers) string {
	k.t.Helper()
	return k.Serve(component, server.Settings{
		Catalogue: servicetest.Catalogue(k.t, component),
		Provided:  []server.Provided{{Contract: provided, Handlers: handlers}},
		Verifier:  k.Issuer.Verifier(component),
	})
}
