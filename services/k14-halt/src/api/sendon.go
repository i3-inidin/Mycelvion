// What becomes of the connections of callers while this node cannot vouch for the halts.

package api

import (
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// sendingOn is a handler that ends connections while its node cannot vouch for the halts.
type sendingOn struct {
	unit.Handler
	current func() error
}

// SendOn lets the callers of a node go to another one while this node cannot vouch for the halts. The
// name of K14 leads to all nodes, but a connection only to one, and callers keep it as long as it lives.
// So this node ends it after its answer, and the next call needs a new one.
func SendOn(handler unit.Handler, current func() error) unit.Handler {
	return sendingOn{handler, current}
}

// ServeHTTP implements http.Handler.
func (s sendingOn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.current() != nil {
		w.Header().Set("Connection", "close")
	}
	s.Handler.ServeHTTP(w, r)
}
