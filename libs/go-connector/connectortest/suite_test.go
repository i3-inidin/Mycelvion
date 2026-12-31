// The source in memory passes the tests for connectors, so whatever another connector fails in them is a
// fault of its own.

package connectortest_test

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/connectortest"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// open returns a connector for a cabinet. An administrator maps the readers, or the cabinet says who they are.
func open(mode string) connectortest.Open {
	return func(*testing.T, *trusttest.Kernel) connectortest.Subject {
		cabinet := connectortest.NewCabinet()
		return connectortest.Subject{
			Connector: worker.Connector{
				Standard: "files", Workload: "k09-connector-files", Version: "test",
				Open: func(context.Context, *unit.Base) (connector.Adapter, error) { return cabinet, nil },
			},
			Source: cabinet, Mode: mode,
		}
	}
}

// A worker with a long pause between its syncs still begins one when it is asked to, and says why not when
// one runs already.
func TestASyncOnDemand(t *testing.T) {
	cabinet := connectortest.NewCabinet()
	stage := connectortest.Start(t, func(t *testing.T, kernel *trusttest.Kernel) connectortest.Subject {
		subject := open("mapped")(t, kernel)
		subject.Connector.Open = func(context.Context, *unit.Base) (connector.Adapter, error) { return cabinet, nil }
		subject.Settings = map[string]string{"SYNC_INTERVAL": "1h"}
		return subject
	})
	stage.Until("a first sync", func() bool { return stage.State() == syncs.Ready })
	cabinet.Slow(time.Second)
	cabinet.Put(t, "a", "one")
	if err := stage.Sync(syncs.Delta); err != nil {
		t.Fatal(err)
	}
	stage.Until("a second sync", func() bool { return len(cabinet.Asked()) > 1 })
	if refused, isProblem := problem.As(stage.Sync(syncs.Full)); !isProblem || refused.Class != problem.Conflict {
		t.Errorf("a second sync at a time: %v", refused)
	}
	stage.Await(map[string]string{"a": "one"})
}

func TestASourceWithAMapping(t *testing.T) { connectortest.Check(t, open("mapped")) }

func TestASourceWithRightsOfItsOwn(t *testing.T) { connectortest.Check(t, open("taken_over")) }
