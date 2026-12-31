// Package contracttest checks that a unit fulfils the contracts it provides, without knowing what
// the unit does (I-21): every operation answers as the contract says, takes only the callers the
// contract names, leaves the reason of a refusal in the evidence chain, stops during a halt, and tells
// K15 how it is without naming people. The same test holds from the first start of a unit, when
// nothing is built yet, to the finished one.
package contracttest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

const (
	person = "p-01h2xcejqtf2nbrexx3vqjhp41"
	// haltWait bounds how long a unit may take to notice a halt; its follower is told at once.
	haltWait = 10 * time.Second
)

// parts of components that contracts name as consumers besides the components themselves.
var parts = []string{"k01-front", "k01-voice", "k09-connector-files", "k11-adapter-files"}

// Unit is what is checked.
type Unit struct {
	Component unit.Component
	// Settings are those of the unit itself; the test adds what every unit has.
	Settings map[string]string
	// Neighbours starts stand-ins for the components without which the unit can answer nothing, and returns
	// the settings that name them.
	Neighbours func(kernel *trusttest.Kernel) map[string]string
	// DuringHalt names the operations that also run during a halt.
	DuringHalt []string
	// NoHalts says that the design of the component names no halts, so that nothing stops it.
	NoHalts bool
}

// Check runs a unit against stand-ins of the trust kernel and reports every fault.
func Check(t *testing.T, checked Unit) {
	t.Helper()
	for _, fault := range Faults(t, checked) {
		t.Error(fault)
	}
}

// Faults runs a unit and returns in what it does not fulfil its contracts.
func Faults(t *testing.T, checked Unit) []string {
	t.Helper()
	kernel := trusttest.New(t)
	kernel.Rules.Allow(func(trusttest.Asked) bool { return true })
	provided := make(chan []*contract.Contract, 1)
	build := checked.Component.Build
	checked.Component.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		handler, err := build(ctx, base)
		if err == nil {
			provided <- handler.Provides()
		}
		return handler, err
	}
	settings := map[string]string{}
	maps.Copy(settings, checked.Settings)
	if checked.Neighbours != nil {
		maps.Copy(settings, checked.Neighbours(kernel))
	}
	started := kernel.Start(checked.Component, settings)
	run := &checks{
		Unit: checked, t: t, kernel: kernel, address: started.Address(), contracts: <-provided,
		session: kernel.Issuer.Session(callctx.Token{Subject: person}), clients: map[string]*client.Client{},
	}
	run.answers()
	run.strangers()
	run.withoutEvidence()
	run.halts()
	if err := started.Stop(); err != nil {
		run.fault("the unit does not end in order: %v", err)
	}
	run.telemetry()
	return run.faults
}

// checks collects the faults of one unit.
type checks struct {
	Unit

	t         *testing.T
	kernel    *trusttest.Kernel
	address   string
	contracts []*contract.Contract
	session   *trusttest.Session
	clients   map[string]*client.Client
	faults    []string
}

// fault adds a fault.
func (c *checks) fault(format string, arguments ...any) {
	c.faults = append(c.faults, fmt.Sprintf(format, arguments...))
}

// operations returns what other components can call. Callers from outside prove themselves in other
// ways, which only K01 knows; its own tests cover them.
func (c *checks) operations() []*contract.Operation {
	var all []*contract.Operation
	for _, each := range c.contracts {
		all = append(all, each.Operations()...)
	}
	return slices.DeleteFunc(all, func(operation *contract.Operation) bool {
		return operation.Callers() == contract.External
	})
}

// telemetry checks what the unit has told K15: its state and its requests, and never who asked.
func (c *checks) telemetry() {
	reported := c.kernel.Collector.Reported(c.Component.Workload)
	prefix := "mycelvion." + c.Component.Number() + "."
	for _, name := range []string{"ready", "requests.duration"} {
		if !strings.Contains(reported, prefix+name) {
			c.fault("the unit does not report %s to K15", prefix+name)
		}
	}
	if strings.Contains(reported, person) {
		c.fault("the unit tells K15 who has asked")
	}
}

// workloads returns every name a caller can have, first those that may call the operation.
func workloads(operation *contract.Operation) (allowed, strangers []string) {
	names := slices.Clone(parts)
	for number := range 22 {
		names = append(names, fmt.Sprintf("k%02d", number+1))
	}
	for _, name := range names {
		if operation.AllowsCaller(name) {
			allowed = append(allowed, name)
		} else {
			strangers = append(strangers, name)
		}
	}
	return allowed, strangers
}

// answers calls every operation as each of its consumers. The unit may refuse a request that means
// nothing, but not for a reason that lies in the frame of the unit.
func (c *checks) answers() {
	for _, operation := range c.operations() {
		allowed, _ := workloads(operation)
		for _, caller := range allowed {
			code := c.call(operation, caller)
			class, reason, _ := strings.Cut(code, ".")
			frame := reason == "edge" || reason == "identity" || reason == "context"
			if frame || class == "halted" || class == "internal" {
				c.fault("%s as %s: %s", operation.ID, caller, code)
			}
		}
	}
}

// strangers calls every operation as a component that is not among its consumers.
func (c *checks) strangers() {
	for _, operation := range c.operations() {
		if _, strangers := workloads(operation); len(strangers) > 0 && operation.Callers() != contract.Anonymous {
			if code := c.call(operation, strangers[0]); code != "forbidden.edge" {
				c.fault("%s takes a call of %s: %q", operation.ID, strangers[0], code)
			}
		}
	}
}

// withoutEvidence checks that a refusal whose reason cannot be recorded becomes a halt (I-03).
func (c *checks) withoutEvidence() {
	c.kernel.Chain.Fail("halted.provider")
	defer c.kernel.Chain.Fail("")
	for _, operation := range c.operations() {
		if _, strangers := workloads(operation); len(strangers) > 0 && operation.Callers() != contract.Anonymous {
			if code := c.call(operation, strangers[0]); code != "halted.evidence" {
				c.fault("%s refuses without evidence: %q", operation.ID, code)
			}
			return
		}
	}
}

// halts checks that a halt of the installation stops every operation that is not made for it.
func (c *checks) halts() {
	c.kernel.Halts.Set(halt.Halt{Scope: halt.Installation})
	end := time.Now().Add(haltWait)
	for _, operation := range c.operations() {
		allowed, _ := workloads(operation)
		if len(allowed) == 0 {
			continue
		}
		stops := !c.NoHalts && operation.Callers() != contract.Anonymous && !slices.Contains(c.DuringHalt, operation.ID)
		code := c.call(operation, allowed[0])
		for stops && code != "halted.halt" && time.Now().Before(end) {
			time.Sleep(20 * time.Millisecond)
			code = c.call(operation, allowed[0])
		}
		if halted := strings.HasPrefix(code, "halted."); halted != stops {
			c.fault("%s during a halt: %q", operation.ID, code)
		}
	}
}
