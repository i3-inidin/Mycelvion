// Package events prepares the event transport of an installation (ADR-0036).
package events

import (
	"context"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

// workload is the name in the certificate of the event transport.
const workload = "k18-nats"

// Prepare makes the streams and consumers that are missing at an address, and says what it has made and
// found. After an error the items say how far it came.
func Prepare(
	ctx context.Context, own *identity.Identity, address string, units []transport.Unit, limits transport.Limits,
) ([]transport.Item, error) {
	name := own.Name().Component
	rights, err := checkRights(ctx, own, address, units)
	if err != nil {
		return []transport.Item{rights}, explain(name, err)
	}
	connection, err := transport.Dial(address, name, own.ClientTLS(workload))
	if err != nil {
		return []transport.Item{rights}, explain(name, err)
	}
	defer connection.Close()
	server, err := jetstream.New(connection)
	if err != nil {
		return []transport.Item{rights}, explain(name, err)
	}
	items, err := transport.Prepare(ctx, server, units, limits)
	return append([]transport.Item{rights}, items...), explain(name, err)
}

// checkRights finds out whether the server has read the configuration of this release, and says what to do if
// it has not. With an error the item is Unknown.
func checkRights(
	ctx context.Context, own *identity.Identity, address string, units []transport.Unit,
) (transport.Item, error) {
	name := own.Name()
	connection, err := transport.Dial(address, name.Component, own.ClientTLS(workload))
	if err != nil {
		return transport.Item{Name: transport.Rights, State: transport.Unknown}, err
	}
	defer connection.Close()
	item, err := transport.CheckRights(ctx, connection,
		transport.Server{Installation: name.Installation, Administrator: name.Component}, units)
	if item.State == transport.Different {
		item.Differences = append(item.Differences, "write it with mycelvion-installer transport, give it to the "+
			"server and send the signal HUP")
	}
	return item, err
}

// explain says for people what an error of the event transport means.
func explain(name string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, nats.ErrAuthorization), errors.Is(err, nats.ErrPermissionViolation):
		return fmt.Errorf("the event transport gives %s no right to make streams; its configuration has to name "+
			"it as the administrator: %w", name, err)
	default:
		return fmt.Errorf("the event transport: %w", err)
	}
}
