// Package transport describes the event transport of an installation from the contracts: who may
// publish and follow what, and which streams and consumers exist (ADR-0036). Units may only use
// them; the administrator of the transport, a part of K18, creates them.
package transport

import (
	"crypto/tls"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	// connectTime bounds one attempt to connect.
	connectTime = 5 * time.Second
	// reconnectPause is the time between two attempts.
	reconnectPause = time.Second
)

// Dial connects a workload with the transport. TLS starts before the first byte of the protocol.
// Nothing is kept while the connection is missing: whoever publishes learns it at once.
func Dial(address, workload string, settings *tls.Config, options ...nats.Option) (*nats.Conn, error) {
	return nats.Connect("nats://"+address, append([]nats.Option{
		nats.Name(workload), nats.Secure(settings), nats.TLSHandshakeFirst(), nats.Timeout(connectTime),
		nats.CustomInboxPrefix(inbox(workload)), nats.ReconnectWait(reconnectPause), nats.ReconnectBufSize(-1),
	}, options...)...)
}

// inbox is where a workload gets its answers. Nobody else may subscribe to it.
func inbox(workload string) string {
	return "_INBOX_" + workload
}
