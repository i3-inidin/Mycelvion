// The TLS listener of a component with its limits and an orderly end.

package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

// The time limits of connections. Answers have their own limit, because streams stay open.
const (
	headerTimeout   = 5 * time.Second
	readTimeout     = 30 * time.Second
	idleTimeout     = 90 * time.Second
	shutdownTimeout = 20 * time.Second
	// closePause is how long a connection may have no request while the server ends.
	closePause = time.Second
	// maxHeaders is the total size of request headers every component accepts (interface catalogue 3).
	maxHeaders = 64 << 10
)

// Listen serves until the context ends. Then streams end at once and running requests get time to
// finish.
func Listen(
	ctx context.Context, listener net.Listener, settings *tls.Config, handler http.Handler, log *slog.Logger,
) error {
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	unused := &connections{since: map[net.Conn]time.Time{}}
	web := &http.Server{
		Handler:           handler,
		TLSConfig:         settings,
		ReadHeaderTimeout: headerTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaders,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		ConnState:         unused.note,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(base, stoppingKey{}, ctx)
		},
	}
	ended := make(chan error, 1)
	go func() { ended <- web.ServeTLS(listener, "", "") }()
	select {
	case err := <-ended:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	go unused.end(limited)
	if err := web.Shutdown(limited); err != nil {
		return fmt.Errorf("stop serving: %w", err)
	}
	if err := <-ended; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// connections knows the connections that have no request. net/http never tells an HTTP/2 connection
// that is set up while the shutdown begins that it should end, because it registers it too late; the
// shutdown would wait for it until its time is up.
type connections struct {
	mu    sync.Mutex
	since map[net.Conn]time.Time
}

// note is called for every change of a connection.
func (c *connections) note(connection net.Conn, state http.ConnState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch state {
	case http.StateNew, http.StateIdle:
		c.since[connection] = time.Now()
	default:
		delete(c.since, connection)
	}
}

// end closes connections without a request until the context ends.
func (c *connections) end(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(closePause):
		}
		for _, connection := range c.unused() {
			_ = connection.Close()
		}
	}
}

// unused returns the connections that have had no request for closePause.
func (c *connections) unused() []net.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	var found []net.Conn
	for connection, since := range c.since {
		if time.Since(since) >= closePause {
			found = append(found, connection)
		}
	}
	return found
}
