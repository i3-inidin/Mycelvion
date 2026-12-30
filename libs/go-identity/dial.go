// How a connection to a component is opened that may have several instances.

package identity

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"
)

// opening is how long it may take until a component has proven its name on a new connection. All
// addresses of its host share this time.
const opening = 10 * time.Second

// dial opens connections to the first address of a host at which the component proves its name. An
// instance whose machine is gone or whose process hangs gives no answer in its share of the time, and so
// it does not hide the others. When a call ends sooner, net/http lets the attempt go on, and the next
// call gets the connection.
func dial(settings *tls.Config) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, opening)
		defer cancel()
		places, err := net.DefaultResolver.LookupHost(ctx, host)
		if err != nil {
			return nil, err
		}
		own := settings.Clone()
		own.NextProtos, own.ServerName = []string{"h2", "http/1.1"}, host
		var failures []error
		for _, place := range places {
			share, end := context.WithTimeout(ctx, opening/time.Duration(len(places)))
			connection, err := (&tls.Dialer{Config: own}).DialContext(share, network, net.JoinHostPort(place, port))
			end()
			if err == nil {
				return connection, nil
			}
			failures = append(failures, fmt.Errorf("%s: %w", place, err))
		}
		return nil, errors.Join(failures...)
	}
}
