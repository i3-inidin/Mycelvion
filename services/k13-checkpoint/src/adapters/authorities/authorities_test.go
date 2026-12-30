package authorities

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// text is what gets a time stamp.
var text = []byte("mycelvion/example\n8\n")

// serve lets an authority answer without TLS.
func serve(t *testing.T, authority http.Handler) Authority {
	t.Helper()
	server := httptest.NewServer(authority)
	t.Cleanup(server.Close)
	return at(t, server.URL+"/tsa")
}

// at returns the authority at an address.
func at(t *testing.T, text string) Authority {
	t.Helper()
	address, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return Authority{Address: address}
}

// gone returns an authority that does not answer any more.
func gone(t *testing.T) Authority {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	return at(t, server.URL)
}

// trust returns the authorities of a reader who trusts one.
func trust(t *testing.T, authority *timestamptest.Authority) *timestamp.Authorities {
	t.Helper()
	trusted, err := timestamp.ParseAuthorities(authority.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	return trusted
}

// comes checks that a time stamp comes from one of the authorities.
func comes(t *testing.T, trusted *timestamp.Authorities, chosen ...Authority) {
	t.Helper()
	stamp, err := New(chosen, trusted).Stamp(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := timestamp.Open(stamp.Token, text, trusted)
	if err != nil || !opened.Time.Equal(stamp.Time.Time) || stamp.Provider != "127.0.0.1" {
		t.Errorf("%+v, %v; the token says %s", stamp, err, opened.Time)
	}
}

func TestATimeStampComes(t *testing.T) {
	authority := timestamptest.New(t)
	comes(t, trust(t, authority), serve(t, authority))
}

func TestTheSecondAuthorityIsAskedWhenTheFirstHasNone(t *testing.T) {
	authority, stranger := timestamptest.New(t), timestamptest.New(t)
	comes(t, trust(t, authority), gone(t), serve(t, authority))
	comes(t, trust(t, authority), serve(t, stranger), serve(t, authority))
	if stranger.Asked() != 1 || authority.Asked() != 2 {
		t.Errorf("asked %d and %d times", stranger.Asked(), authority.Asked())
	}
	comes(t, trust(t, authority), serve(t, authority), serve(t, stranger))
	if stranger.Asked() != 1 {
		t.Error("the second authority was asked although the first has answered")
	}
}

// fails checks why no time stamp comes. Only an authority that has answered has an outage.
func fails(t *testing.T, trusted *timestamp.Authorities, outage bool, reason string, chosen ...Authority) {
	t.Helper()
	stamp, err := New(chosen, trusted).Stamp(t.Context(), text)
	if err == nil || errors.Is(err, stamps.ErrOutage) != outage || !strings.Contains(err.Error(), reason) {
		t.Errorf("%+v, %v; expected %q", stamp, err, reason)
	}
}

func TestAnAnswerWithoutATimeStampIsAnOutage(t *testing.T) {
	authority, refusing := timestamptest.New(t), timestamptest.New(t)
	refusing.Change(timestamptest.Changes{Refusal: 2})
	working := serve(t, authority)
	for reason, handler := range map[string]http.Handler{
		"status 503": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}),
		"status 307":       http.RedirectHandler(working.Address.String(), http.StatusTemporaryRedirect),
		"gave no time":     refusing,
		"no valid time":    http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(text) }),
		"unknown authorit": timestamptest.New(t),
		"more than 65536 bytes": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(make([]byte, timestamp.MaxAnswer+1))
		}),
	} {
		t.Run(reason, func(t *testing.T) {
			fails(t, trust(t, authority), true, reason, serve(t, handler))
		})
	}
	if authority.Asked() != 0 {
		t.Error("an authority was asked that nobody has chosen")
	}
}

func TestNobodyAnswers(t *testing.T) {
	authority := timestamptest.New(t)
	fails(t, nil, false, "no authority for time stamps is set")
	fails(t, trust(t, authority), false, "127.0.0.1: ", gone(t))
	busy := serve(t, http.NotFoundHandler())
	fails(t, trust(t, authority), true, "status 404", gone(t), busy)
	cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("half"))
	})
	fails(t, trust(t, authority), false, "unexpected EOF", serve(t, cut))
}

// certificate returns a TLS certificate for this machine with a key for ML-DSA-65. It vouches for itself.
func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	raw, err := x509.CreateCertificate(rand.Reader, template, template, key.PublicKey(), key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}
}

// secured lets an authority answer over TLS. Whoever asks takes its certificate for good. Without one the
// authority has a classical certificate.
func secured(t *testing.T, authority http.Handler, certificates ...tls.Certificate) Authority {
	t.Helper()
	server := httptest.NewUnstartedServer(authority)
	server.TLS = &tls.Config{Certificates: certificates, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	t.Cleanup(server.Close)
	made := at(t, server.URL)
	made.Anchor = x509.NewCertPool()
	made.Anchor.AddCert(server.Certificate())
	return made
}

func TestOverTLSOnlyTheChosenAnchorCounts(t *testing.T) {
	authority := timestamptest.New(t)
	trusted, service := trust(t, authority), secured(t, authority, certificate(t))
	comes(t, trusted, service)
	unknown := service
	unknown.Anchor = nil
	fails(t, trusted, false, "unknown authority", unknown)
	unknown.Anchor = secured(t, authority, certificate(t)).Anchor
	fails(t, trusted, false, "certificate", unknown)
	fails(t, trusted, false, "127.0.0.1: ", secured(t, authority)) // it has no post-quantum certificate
	if authority.Asked() != 1 {
		t.Errorf("asked %d times", authority.Asked())
	}
}
