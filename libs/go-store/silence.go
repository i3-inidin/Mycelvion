// What happens when the server says nothing any more. It has lost its power, or nobody can reach it: then
// not even its machine confirms what it gets, and the connection ends by itself. Or it hangs: then its
// machine still confirms everything, and only a question without an answer shows it. A statement that takes
// long on a server that lives is neither, and nobody can tell it from one on a server that hangs. It ends
// with the time of its caller, like everybody who waits for a free connection.

package store

import (
	"context"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// reachTimeout bounds the time in which the machine of the server has to answer a new connection. That
	// does not depend on how much the server has to do, and one packet may get lost.
	reachTimeout = 2 * time.Second
	// silence is the time after which a connection ends whose other side confirms nothing, and signs the
	// time between two questions to the machine of the server when nothing else is said.
	silence = 3 * time.Second
	signs   = time.Second
	// rest is the time after which a connection has to show that its server lives before it is used again,
	// and answerTimeout how long the server may take for that.
	rest          = time.Second
	answerTimeout = 2 * time.Second

	// used is the name under which a connection knows when it was used the last time.
	used = "mycelvion.used"
)

// dialer opens connections that end by themselves when the other side is gone.
func dialer() *net.Dialer {
	return &net.Dialer{
		Timeout: reachTimeout,
		KeepAliveConfig: net.KeepAliveConfig{
			Enable: true, Idle: signs, Interval: signs, Count: int(silence / signs),
		},
		Control: endInSilence,
	}
}

// acquire takes a connection from the pool whose server lives, or a new one.
func (s *Store) acquire(ctx context.Context) (*pgxpool.Conn, error) {
	for {
		taken, err := s.pool.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		if s.lives(ctx, taken.Conn()) {
			return taken, nil
		}
		drop(ctx, taken)
	}
}

// release gives a connection back.
func (s *Store) release(ctx context.Context, taken *pgxpool.Conn) {
	connection := taken.Conn()
	if connection.IsClosed() {
		drop(ctx, taken)
		return
	}
	connection.PgConn().CustomData()[used] = time.Now()
	taken.Release()
}

// lives reports whether a connection can be used. If the server does not answer on one that has rested, it
// will not do so on the others either: all that rest are closed, so that nobody waits for each of them.
func (s *Store) lives(ctx context.Context, connection *pgx.Conn) bool {
	last, known := connection.PgConn().CustomData()[used].(time.Time)
	if !known || time.Since(last) <= rest {
		return true
	}
	asked, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	if connection.Ping(asked) == nil {
		return true
	}
	if asked.Err() != nil && ctx.Err() == nil {
		s.pool.Reset()
	}
	return false
}

// drop closes a connection and gives its place in the pool to the next one at once. The pool itself would
// keep the place until the server has said goodbye, for up to 15 seconds.
func drop(ctx context.Context, taken *pgxpool.Conn) {
	_ = taken.Hijack().Close(ctx) // Nobody needs the connection any more, whatever its server says.
}
