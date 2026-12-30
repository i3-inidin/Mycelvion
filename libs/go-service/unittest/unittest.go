// Package unittest runs a small unit inside a test, for libraries that work within the frame of a
// unit: settings, identity, health, parts that end with it.
package unittest

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// Run starts a unit without operations and returns when build has ended. The unit runs until the
// test ends or stop is called, and the test fails if it does not end in order. The error is the one
// with which the start of the unit failed.
func Run(
	t *testing.T, installation *servicetest.Installation, workload string, settings map[string]string,
	build func(ctx context.Context, base *unit.Base) error,
) (stop func(), err error) {
	t.Helper()
	component := unit.Component{Workload: workload, Version: "test"}
	component.Catalogue = servicetest.Catalogue(t, component.Number())
	component.Enrol = func(context.Context, identity.Name, *config.Reader) (*identity.Identity, error) {
		return installation.Authority.Identity(context.WithoutCancel(t.Context()), workload)
	}
	built := make(chan struct{})
	component.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		if err := build(ctx, base); err != nil {
			return nil, err
		}
		close(built)
		return base.Serve(server.Settings{})
	}
	ctx, end := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- unit.Run(ctx, component, reader(component.Number(), settings), log(t)) }()
	select {
	case <-built:
	case err := <-ended:
		end()
		return nil, err
	}
	stop = sync.OnceFunc(func() {
		end()
		if err := <-ended; err != nil {
			t.Errorf("%s ended with an error: %v", workload, err)
		}
	})
	t.Cleanup(stop)
	return stop, nil
}

// reader returns the settings of a unit that listens on free ports of this machine.
func reader(component string, settings map[string]string) *config.Reader {
	all := map[string]string{
		"INSTALLATION": "test", "PROFILE": "development", "LISTEN": "127.0.0.1:0", "HEALTH_LISTEN": "127.0.0.1:0",
		"START_WAIT": "5s",
	}
	for name, value := range settings {
		all[name] = value
	}
	prefix := "MYCELVION_" + strings.ToUpper(component) + "_"
	return config.New(component, func(name string) (string, bool) {
		value, found := all[strings.TrimPrefix(name, prefix)]
		return value, found
	})
}

// log writes the log of the unit into the output of the test.
func log(t *testing.T) *slog.Logger {
	return slog.New(slog.NewTextHandler(t.Output(), nil))
}
