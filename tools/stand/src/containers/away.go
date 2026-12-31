// Containers that go away without a warning: they lose their power, or they hang. Pause and Resume end and
// start units in an orderly way.

package containers

import (
	"context"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// Containers that are no units, by the names under which they go away.
const (
	Database = databaseName
	Events   = eventsName
	// Provider answers as the identity provider of the customer.
	Provider = outside.CustomerName
)

// Kill takes the power from containers, so that they can finish nothing. Without a name it takes it from
// all.
func (s *Stand) Kill(ctx context.Context, places ...string) error {
	return s.compose(ctx, append([]string{"kill"}, places...)...)
}

// Revive gives containers their power back. It does not wait for anything that they do then.
func (s *Stand) Revive(ctx context.Context, places ...string) error {
	return s.compose(ctx, append([]string{"start"}, places...)...)
}

// Freeze lets containers hang: they keep their connections, get new ones and answer nobody.
func (s *Stand) Freeze(ctx context.Context, places ...string) error {
	return s.compose(ctx, append([]string{"pause"}, places...)...)
}

// Thaw lets containers go on where they have stopped.
func (s *Stand) Thaw(ctx context.Context, places ...string) error {
	return s.compose(ctx, append([]string{"unpause"}, places...)...)
}
