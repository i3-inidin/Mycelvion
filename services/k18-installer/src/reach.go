// Whether the servers answer at all, which the program asks before it has a certificate.

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

// reaching is how long a server has to take a connection.
const reaching = 10 * time.Second

// reach connects to each address once. K22 takes a credential only one time, so a server that does not run or
// a wrong address must show before that. Who answers there, and whether they let the program in, shows only
// with the certificate.
func reach(ctx context.Context, servers []target) error {
	dialer := net.Dialer{Timeout: reaching}
	var faults []error
	for _, each := range servers {
		connection, err := dialer.DialContext(ctx, "tcp", each.address)
		if err == nil {
			err = connection.Close()
		}
		if err != nil {
			faults = append(faults, fmt.Errorf("%s: %w", each.name, err))
		}
	}
	if len(faults) > 0 {
		return fmt.Errorf("%w; nothing was made, and the credential is still good", errors.Join(faults...))
	}
	return nil
}

// target is a server that the program prepares.
type target struct{ name, address string }

// next adds to an error what the next start needs, when nothing has kept the certificate.
func next(err error, state string) error {
	if err == nil || state != "" {
		return err
	}
	return fmt.Errorf("%w; K22 has taken the credential, and without the option -state nothing has kept the "+
		"certificate, so the next start needs a new credential", err)
}
