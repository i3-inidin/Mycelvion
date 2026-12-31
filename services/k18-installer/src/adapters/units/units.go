// Package units looks whether every unit of an installation answers under its own name.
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
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

const (
	// patience is how long an address has to answer and to prove a name.
	patience = 10 * time.Second
	// atOnce is how many connections are opened at the same time.
	atOnce = 32
)

// Look returns the look at all units of an installation, with the identity of the check.
func Look(own *identity.Identity, units []installation.Unit) readiness.Look {
	return func(ctx context.Context) readiness.ByItem {
		findings := make([]*readiness.Finding, len(units))
		turns := make(chan struct{}, atOnce)
		var underWay sync.WaitGroup
		for index, unit := range units {
			underWay.Go(func() { findings[index] = look(ctx, own, unit, turns) })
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
	if proven := len(findings) - len(all); proven > 0 {
		text := fmt.Sprintf("%d of %d units have proved their names.", proven, len(findings))
		all = append(all, readiness.Right("", text))
	}
	return append(all, readiness.Unseen("", "Whether each of them is ready now cannot be seen yet: "+
		"a unit says it only on its own machine and to K15.", nil))
}

// look looks at a unit and returns what is wrong with it, or nil. Every address has a turn of its own.
func look(
	ctx context.Context, own *identity.Identity, unit installation.Unit, turns chan struct{},
) *readiness.Finding {
	failures := make([]error, len(unit.Addresses))
	var underWay sync.WaitGroup
	for index, address := range unit.Addresses {
		underWay.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			failures[index] = prove(ctx, own, unit.Workload, address)
		})
	}
	underWay.Wait()
	cause := errors.Join(failures...)
	if cause == nil {
		return nil
	}
	return new(judge(ctx, unit.Workload, cause))
}

// prove opens a connection to a unit, which has to prove its name on it, and ends it at once.
func prove(ctx context.Context, own *identity.Identity, workload string, address *url.URL) error {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	dialer := tls.Dialer{Config: own.ClientTLS(workload)}
	connection, err := dialer.DialContext(ctx, "tcp", installation.Endpoint(address))
	if err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	_ = connection.Close() // the unit has proved its name already
	return nil
}

// judge says in plain words what it means that a unit has not proved its name.
func judge(ctx context.Context, workload string, cause error) readiness.Finding {
	switch {
	case errors.Is(cause, identity.ErrWrongPeer):
		return readiness.Wrong(workload, "Another component of the installation answers at its address.", cause)
	case errors.Is(cause, identity.ErrRevoked):
		return readiness.Wrong(workload, "Its certificate is revoked.", cause)
	case errors.Is(cause, identity.ErrUntrusted):
		return readiness.Wrong(workload, "What answers at its address has no valid certificate of the installation.",
			cause)
	case ctx.Err() != nil:
		return readiness.Unseen(workload, "The time for the check was over before it had proved its name.", cause)
	default:
		return readiness.Wrong(workload, "It could not be reached, or it did not prove its name.", cause)
	}
}
