// Only one preparation works on a server at a time.

package databases

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The lock is one of the server, so it holds whichever machine a preparation runs on.
const (
	take = "SELECT pg_try_advisory_lock(hashtextextended('preparation of the databases', 0))"
	free = "SELECT pg_advisory_unlock(hashtextextended('preparation of the databases', 0))"
)

// ErrAtWork means that another preparation works on the same server. Two at a time could take the half written
// file of the other one for one that no login needs.
var ErrAtWork = errors.New("another preparation is working on the databases of this server at this moment, so " +
	"this one has made nothing. Wait until the other one has ended, then start again")

// alone takes the lock and returns what gives it back. It does not wait: a person decides what happens next.
func alone(ctx context.Context, server *pgx.Conn) (release func(), err error) {
	var taken bool
	if err := server.QueryRow(ctx, take).Scan(&taken); err != nil {
		return nil, fmt.Errorf("make sure that nobody else prepares the databases: %w", err)
	}
	if !taken {
		return nil, ErrAtWork
	}
	return func() {
		// The lock ends with the connection at the latest.
		_, _ = server.Exec(context.WithoutCancel(ctx), free)
	}, nil
}
