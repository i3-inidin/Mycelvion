// The TLS listener of a component with its limits and an orderly end.

package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"strings"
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
	return serve(ctx, handler, log, func(web *http.Server) error {
		web.TLSConfig = settings
		return web.ServeTLS(listener, "", "")
	})
}

// ListenPlain does the same without TLS. It is only for the way between a companion and its program,
// which knows no certificates with ML-DSA: nobody else may reach the listener (K18 LLD 5.1).
func ListenPlain(ctx context.Context, listener net.Listener, handler http.Handler, log *slog.Logger) error {
	return serve(ctx, onlyRequests(handler), log, func(web *http.Server) error { return web.Serve(listener) })
}

// onlyRequests keeps the beginning of an HTTP/2 connection from the handler. Without TLS nobody has
// agreed on HTTP/2, but some programs try it again and again, and net/http passes what they say on as
// a request with the method PRI. To the handler it would look like a forbidden call.
func onlyRequests(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusHTTPVersionNotSupported)
			return
		}
		handler.ServeHTTP(w, r)
	})
}

// serve runs a server with the limits every unit has and ends it in order.
func serve(
	ctx context.Context, handler http.Handler, log *slog.Logger, listen func(web *http.Server) error,
) error {
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	unused := &connections{since: map[net.Conn]time.Time{}}
	web := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: headerTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaders,
		ErrorLog:          ConnectionLog(log),
		ConnState:         unused.note,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(base, stoppingKey{}, ctx)
		},
	}
	ended := make(chan error, 1)
	go func() { ended <- listen(web) }()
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

// ConnectionLog returns the log for what net/http says about connections, such as a failed handshake.
// Its words become the error of a line whose text is fixed, as for every line of a unit (K15 LLD 2).
func ConnectionLog(log *slog.Logger) *stdlog.Logger {
	return stdlog.New(connectionLog{log}, "", 0)
}

type connectionLog struct{ log *slog.Logger }

// Write implements io.Writer.
func (c connectionLog) Write(text []byte) (int, error) {
	c.log.Warn("connection failed", "error", strings.TrimSpace(string(text)))
	return len(text), nil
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
