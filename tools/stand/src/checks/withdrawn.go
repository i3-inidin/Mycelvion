// How long the units take new connections of a component whose certificate K14 has revoked (ADR-0032, E0-6;
// K22 LLD 5).

package checks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// Former is a component that only has a certificate, so that the check can have it revoked.
	Former = "k18-former"

	certificateContract = "k22.certificates.v1"
	// listing is how often a unit gets the revocation lists (K22 LLD 5).
	listing = 5 * time.Minute
	// knocking is the time between two connections to a unit, entering how long one may take, and misses how
	// many must fail one after the other until the unit counts as shut.
	knocking = time.Second
	entering = 10 * time.Second
	misses   = 3
)

// gateway is one instance of a unit, to which a connection can go.
type gateway struct {
	unit  installation.Unit
	place string
}

// withdrawn has the certificate of a component revoked and measures for every instance of every unit how
// long it goes on to take new connections with it.
func (c callers) withdrawn(ctx context.Context) error {
	own, err := c.stand.Identity(ctx, Former)
	if err != nil {
		return err
	}
	var gates []gateway
	for _, unit := range c.units.Units {
		for _, place := range unit.Places() {
			gates = append(gates, gateway{unit, place})
		}
	}
	if err := c.open(ctx, own, gates); err != nil {
		return fmt.Errorf("before the certificate is revoked: %w", err)
	}
	if err := c.revoke(ctx, own); err != nil {
		return fmt.Errorf("K14 has the certificate revoked: %w", err)
	}
	var (
		group sync.WaitGroup
		took  = make([]stop, len(gates))
		began = time.Now()
	)
	for index, each := range gates {
		group.Go(func() { took[index] = stop{each.place, c.shuts(ctx, own, each, began)} })
	}
	group.Wait()
	table, late := shutting(took)
	fmt.Print(table)
	// A unit that takes nobody any more has not noticed the revocation.
	other, err := c.stand.Identity(ctx, "k15")
	if err == nil {
		err = c.open(ctx, other, gates)
	}
	if err != nil {
		err = fmt.Errorf("a component whose certificate counts: %w", err)
	}
	return errors.Join(late, err, summed("How long the units take connections with a revoked certificate", table))
}

// open checks that every unit takes a new connection of a component.
func (c callers) open(ctx context.Context, own *identity.Identity, gates []gateway) error {
	var (
		group  sync.WaitGroup
		faults = make([]error, len(gates))
	)
	for index, each := range gates {
		group.Go(func() {
			if err := c.enter(ctx, own, each); err != nil {
				faults[index] = fmt.Errorf("%s takes no connection: %w", each.place, err)
			}
		})
	}
	group.Wait()
	return errors.Join(faults...)
}

// enter opens a new connection to a unit and sends a request. Whatever the unit answers, it has taken the
// connection.
func (c callers) enter(ctx context.Context, own *identity.Identity, to gateway) error {
	ctx, cancel := context.WithTimeout(ctx, entering)
	defer cancel()
	way := own.Transport(to.unit.Workload)
	defer way.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.stand.Address(to.place), nil)
	if err != nil {
		return err
	}
	response, err := way.RoundTrip(request)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

// revoke lets K14 have the certificate of a component revoked.
func (c callers) revoke(ctx context.Context, own *identity.Identity) error {
	calls, err := c.client(ctx, "k14", certificateContract, nil)
	if err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	_, err = calls.Call(ctx, "revokeCertificate", client.Input{
		Path: map[string]string{
			"tenant": containers.Name, "issuer": localca.ID, "serial": own.Certificate().SerialNumber.Text(16),
		},
		Body: map[string]string{"reason": "privilegeWithdrawn"},
	}, nil)
	return err
}

// shuts connects to a unit again and again until it takes no connection any more, and returns when the last
// one began that it has taken.
func (c callers) shuts(ctx context.Context, own *identity.Identity, to gateway, began time.Time) time.Duration {
	var last time.Duration
	for missed := 0; missed < misses; {
		at := time.Since(began)
		if c.enter(ctx, own, to) == nil {
			last, missed = at, 0
		} else {
			missed++
		}
		if at > listing+further || pass(ctx, knocking) != nil {
			break
		}
	}
	return last
}

// shutting returns a table of how long the units went on, and an error for every one that did too long.
func shutting(took []stop) (table string, late error) {
	slices.SortFunc(took, func(a, b stop) int { return cmp.Compare(a.after, b.after) })
	last := took[len(took)-1]
	text := &strings.Builder{}
	text.WriteString("| Units | Half | Longest | Slowest unit | At most | The design says so in |\n" +
		"|---|---|---|---|---|---|\n")
	fmt.Fprintf(text, "| %d | %s | %s | %s | %s | K22 LLD 5 |\n",
		len(took), rounded(took[len(took)/2].after), rounded(last.after), last.unit, listing)
	for _, each := range took {
		if each.after > listing+slack {
			late = errors.Join(late, fmt.Errorf(
				"%s still takes connections with a revoked certificate after %s", each.unit, rounded(each.after)))
		}
	}
	return text.String(), late
}
