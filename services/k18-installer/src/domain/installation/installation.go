// Package installation says where an installation answers, as far as the installer needs it.
package installation

import (
	"cmp"
	"net"
	"net/url"
)

// Installation is what whoever runs the units has written down about them (contract k18.installation.v1).
type Installation struct {
	// Name is the name of the installation in the certificates of its units.
	Name  string
	Units []Unit
	// Database and Events are host and port of the database server and of the event transport; empty when nobody
	// has written them down.
	Database, Events string
}

// Unit is something that answers with a certificate of K22: a unit, or a program that is not ours, at its
// companion.
type Unit struct {
	// Workload is the name in its certificate.
	Workload string
	// Addresses are https addresses without a path. The other units use the first one; every further one leads
	// to a single instance.
	Addresses []*url.URL
}

// Unit returns the unit with a name.
func (i Installation) Unit(workload string) (Unit, bool) {
	for _, each := range i.Units {
		if each.Workload == workload {
			return each, true
		}
	}
	return Unit{}, false
}

// Endpoint returns host and port of an https address, for connections that carry no HTTP.
func Endpoint(address *url.URL) string {
	return net.JoinHostPort(address.Hostname(), cmp.Or(address.Port(), "443"))
}
