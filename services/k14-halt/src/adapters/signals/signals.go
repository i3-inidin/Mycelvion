// Package signals brings K14 what other components say: the heartbeats of K13, the findings of K15, and
// the answers of K13 and K18 when they are asked.
package signals

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/watch"
)

// Heartbeats is the subject of k13.events.v1 with the state of the evidence chain.
const Heartbeats = "mycelvion.k13.state"

// Findings is the subject of k15.events.v1 with what K15 has found.
const Findings = "mycelvion.k15.findings"

const (
	heartbeat = "k13.heartbeat"
	anomaly   = "k15.anomaly"
	ready     = "ready"
	halted    = "halted"
)

var (
	//go:embed generated/k13.events.v1.json
	evidenceText []byte
	//go:embed generated/k15.events.v1.json
	qualityText []byte
)

var (
	// EvidenceEvents is the contract k13.events.v1.
	EvidenceEvents = contract.MustLoad(evidenceText)
	// QualityEvents is the contract k15.events.v1.
	QualityEvents = contract.MustLoad(qualityText)
)

// Hear gives a watcher the heartbeats of K13. Every node of K14 hears all of them.
func Hear(bus *events.Bus, watcher *watch.Watcher) error {
	return bus.Watch(EvidenceEvents, Heartbeats, func(event events.Event) {
		var data struct {
			Acceptor string `json:"acceptor"`
		}
		// Whatever does not say that K13 is ready says that it is not.
		err := event.Decode(&data)
		watcher.Heartbeat(err == nil && event.Type == heartbeat && data.Acceptor == ready, event.Time.Time)
	})
}

// Follow brings halts back from their observation when K15 finds an anomaly. One node of K14 handles a
// finding, and it comes again until a majority has it.
func Follow(bus *events.Bus, node watch.Node) error {
	return bus.Follow(QualityEvents, Findings, func(ctx context.Context, event events.Event) error {
		if event.Type != anomaly {
			return nil
		}
		var data struct {
			Dimension string `json:"dimension"`
			Subject   string `json:"subject"`
		}
		if err := event.Decode(&data); err != nil {
			return err
		}
		return watch.Return(ctx, node, watch.Finding{
			Dimension: data.Dimension, Subject: data.Subject, Found: event.Time,
		})
	})
}

// AskEvidence returns the question whether K13 takes entries.
func AskEvidence(calls *client.Client) watch.Ask {
	return func(ctx context.Context) error {
		var health struct {
			Acceptor string `json:"acceptor"`
		}
		return ask(ctx, calls, &health, func() bool { return health.Acceptor != ready })
	}
}

// AskKeys returns the question whether K18 can use its keys. It can also when it is degraded.
func AskKeys(calls *client.Client) watch.Ask {
	return func(ctx context.Context) error {
		var health struct {
			State string `json:"state"`
		}
		return ask(ctx, calls, &health, func() bool { return health.State == halted })
	}
}

// ask gets what a component says about itself. K14 asks on its own account.
func ask(ctx context.Context, calls *client.Client, health any, stopped func() bool) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(halts.Purpose))
	defer cancel()
	if _, err := calls.Call(ctx, "health", client.Input{}, health); err != nil {
		return err
	}
	if stopped() {
		return watch.ErrHalted
	}
	return nil
}
