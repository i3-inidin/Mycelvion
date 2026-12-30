// The way out: a program that is not ours calls workloads of the installation. It asks its companion
// for /<workload>/<path>, and the companion passes the call on with the certificate both have, but
// only to the workloads that the description of the program names (K18 LLD 5.1).

package companion

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

// purpose is that of every call of a program. The program does not know our context, so the companion
// sets it; the provider decides by the certificate.
const purpose = "system.program-call"

// Outbound is the handler for the calls of a program. It asks for no certificate, because the program
// has none: it may listen only where nobody but the program comes (server.ListenPlain).
type Outbound struct {
	settings *Settings
	out      *passage
	ways     map[string]http.Handler
}

// newOutbound prepares the ways to the workloads that a program calls.
func newOutbound(settings *Settings) (*Outbound, error) {
	if settings.Connect == nil || settings.Workload == "" {
		return nil, errors.New("the calls of the program have no certificate")
	}
	made := &Outbound{settings: settings, out: newPassage(settings, outward), ways: map[string]http.Handler{}}
	for name, address := range settings.Reaches {
		if !isPlain(address, "https") {
			return nil, fmt.Errorf("the address of %s is not of the form https://host:port", name)
		}
		made.ways[name] = made.way(name, address)
	}
	return made, nil
}

// way returns the handler that passes calls on to one workload.
func (o *Outbound) way(name string, address *url.URL) http.Handler {
	connection := o.settings.Connect(name)
	// The program and the provider agree on the form of the answer themselves.
	connection.DisableCompression = true
	return http.StripPrefix("/"+name, o.out.proxy(connection, func(request *httputil.ProxyRequest) {
		request.SetURL(address)
	}))
}

// ServeHTTP implements http.Handler for the program.
func (o *Outbound) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	next := o.ways[name]
	if _, err := identity.NewName("installation", name); err != nil {
		// What is no name of a workload could be anything, so it goes into no log.
		name = "unknown"
	}
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(o.settings.Time)
	own := r.Clone(r.Context())
	call.Write(own.Header)
	o.out.carry(w, own, &trip{caller: o.settings.Workload, provider: name}, next)
}
