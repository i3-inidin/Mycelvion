// The connections of a companion to its program.

package companion

import (
	"net/http"
	"strings"
)

// callType is the content type with which every call of gRPC begins.
const callType = "application/grpc"

// ways are the two forms in which a program is asked. A call of gRPC needs HTTP/2, which a program
// without a certificate takes only from somebody who begins with it. Everything else goes over HTTP/1.1,
// which every program knows.
type ways struct {
	usual, calls *http.Transport
}

// newWays prepares the connections. All calls of gRPC share one, the others are kept for as many requests
// as there can be at a time.
func newWays(inFlight int) *ways {
	var second http.Protocols
	second.SetUnencryptedHTTP2(true)
	return &ways{
		usual: &http.Transport{MaxIdleConnsPerHost: inFlight, DisableCompression: true},
		calls: &http.Transport{Protocols: &second, DisableCompression: true},
	}
}

// RoundTrip implements http.RoundTripper.
func (w *ways) RoundTrip(request *http.Request) (*http.Response, error) {
	if isCall(request.Header.Get("Content-Type")) {
		return w.calls.RoundTrip(request)
	}
	return w.usual.RoundTrip(request)
}

// isCall reports whether a content type is that of gRPC, with or without the form of its messages. The
// variant for browsers (application/grpc-web) goes over HTTP/1.1.
func isCall(contentType string) bool {
	form, found := strings.CutPrefix(contentType, callType)
	return found && (form == "" || form[0] == '+' || form[0] == ';')
}
