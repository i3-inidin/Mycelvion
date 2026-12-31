// Package door is the way into a unit from outside the installation, for browsers and programs that
// have no certificate of it. A door shows a certificate that these callers can check by themselves, and
// the log of a door has no addresses of their devices. Only units of K01 have one (K01 LLD part 4, 5).
package door

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// Door is a listener for callers from outside.
type Door struct {
	base        *unit.Base
	log         *slog.Logger
	listener    net.Listener
	certificate *certificate
}

// Open reads the settings of the door, opens it, and looks after its certificate as long as the unit
// runs. Callers wait until Serve answers them.
func Open(ctx context.Context, base *unit.Base) (*Door, error) {
	address := base.Settings.Optional("OUTSIDE_LISTEN", ":8444")
	file := base.Settings.Text("OUTSIDE_CERTIFICATE_FILE")
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	shown := &certificate{file: file, log: base.Log}
	if err := shown.load(); err != nil {
		return nil, err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("open the outer door: %w", err)
	}
	base.Health.AddNotice("certificate for the outside", shown.state)
	base.Go("certificate for the outside", shown.watch)
	return &Door{
		base: base, log: slog.New(discreet{base.Log.Handler()}), listener: listener, certificate: shown,
	}, nil
}

// Log returns the log for everything that has to do with callers from outside. Network addresses do not
// get into it: those of people's devices are personal data.
func (d *Door) Log() *slog.Logger { return d.log }

// Serve answers callers from outside with a handler as long as the unit runs. Nobody is asked for a
// certificate; the handler finds out who somebody is.
func (d *Door) Serve(handler http.Handler) {
	settings := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The same as inside the installation: a caller without a hybrid key exchange cannot connect.
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return d.certificate.current.Load(), nil
		},
	}
	d.base.Go("outer door", func(ctx context.Context) error {
		d.base.Log.InfoContext(ctx, "outer door open", "address", d.listener.Addr().String())
		return server.Listen(ctx, d.listener, settings, handler, d.log)
	})
}
