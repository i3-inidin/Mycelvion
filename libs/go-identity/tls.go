// TLS between components: 1.3, X25519MLKEM768, ML-DSA-65 certificates, nothing else (guideline 7.4).

package identity

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// maxHeader is what a component accepts in request headers (interface catalogue 3): 64 KB in total.
const maxHeader = 64 << 10

// quiet is how long nothing may come on a connection before its other end is asked whether it is still
// there, and also how long that end has to answer.
const quiet = 5 * time.Second

// opening is how long it may take to reach the host of a component, and as long again to check the
// component. Go divides the first between all addresses of the host.
const opening = 10 * time.Second

// ErrWrongPeer is returned when the peer is a component of the installation, but not the one called.
var ErrWrongPeer = errors.New("another component answered")

// base returns the settings that both sides share. The key exchange has one entry on purpose: a peer
// that offers only a classical group cannot connect.
func (i *Identity) base() *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
	}
}

// ServerTLS returns the settings of a component's server. A client certificate is required when
// the server has only operations for components; otherwise one that is sent is checked just as
// strictly, and the operation decides whether it needs one.
func (i *Identity) ServerTLS(certificateRequired bool) *tls.Config {
	settings := i.base()
	settings.ClientAuth = tls.RequestClientCert
	settings.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		return i.current.Load(), nil
	}
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 && !certificateRequired {
			return nil
		}
		_, err := i.trust.Check(state.PeerCertificates, x509.ExtKeyUsageClientAuth)
		return err
	}
	return settings
}

// ClientTLS returns the settings for calls to one component.
func (i *Identity) ClientTLS(component string) *tls.Config {
	settings := i.base()
	settings.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return i.current.Load(), nil
	}
	verifyServer(settings, component, i.trust.Check)
	return settings
}

// check decides about the chain of a peer and returns its name.
type check func(presented []*x509.Certificate, usage x509.ExtKeyUsage) (Name, error)

// verifyServer makes a client check the server's certificate against the trust of the installation
// and by component name. The host name check of the standard library is switched off, because
// components are known by their URI name, not by the DNS name a runtime gives them.
func verifyServer(settings *tls.Config, component string, decide check) {
	settings.InsecureSkipVerify = true //nolint:gosec // VerifyConnection below checks chain and name
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		name, err := decide(state.PeerCertificates, x509.ExtKeyUsageServerAuth)
		if err != nil {
			return err
		}
		if name.Component != component {
			return fmt.Errorf("%s instead of %s: %w", name.Component, component, ErrWrongPeer)
		}
		return nil
	}
}

// Peer returns the component behind a connection that ServerTLS or ClientTLS accepted; false when
// the peer sent no certificate.
func Peer(state *tls.ConnectionState) (Name, bool) {
	if state == nil || len(state.PeerCertificates) == 0 {
		return Name{}, false
	}
	name, err := NameOf(state.PeerCertificates[0])
	return name, err == nil
}

// Transport returns an HTTP transport for calls to one component.
func (i *Identity) Transport(component string) *http.Transport {
	return transport(i.ClientTLS(component))
}

// transport gets calls away from an instance that is gone without a word, as after a loss of power, to
// another one that can answer them: it gives up a connection whose other end is silent, and it does not
// wait for one address of a host until there is no time left for the others.
func transport(settings *tls.Config) *http.Transport {
	return &http.Transport{
		DialContext:            (&net.Dialer{Timeout: opening}).DialContext,
		TLSClientConfig:        settings,
		ForceAttemptHTTP2:      true,
		HTTP2:                  &http.HTTP2Config{SendPingTimeout: quiet, PingTimeout: quiet},
		TLSHandshakeTimeout:    opening,
		IdleConnTimeout:        90 * time.Second,
		MaxIdleConnsPerHost:    16,
		MaxResponseHeaderBytes: maxHeader,
	}
}
