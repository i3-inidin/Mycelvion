// Package idm is K02 as a client of the customer's IDM over OpenID Connect (K02 LLD part 4, 1). It is
// the only source of who somebody is, so K02 speaks with it over a pinned channel and takes nothing
// from it unchecked.
package idm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

const (
	// interval is how often K02 reads the metadata and the keys of an IDM, again how often after a
	// reading that failed.
	interval = 5 * time.Minute
	again    = 10 * time.Second
	// patience bounds one request to an IDM, maxAnswer its answer.
	patience  = 5 * time.Second
	maxAnswer = 1 << 20
	// skew is how far the clocks of K02 and an IDM may be apart (K02 LLD 8).
	skew = 30 * time.Second
)

var (
	errRedirect = errors.New("it answers with a redirect")
	errAnchor   = errors.New("its certificate does not lead to the trust anchor of the configuration; " +
		"an administrator has to find out why")
	errNotYet = errors.New("it was not asked yet")
)

// Settings is what the operator decides for the sign-in over one IDM (contract k02.configuration.v1).
type Settings struct {
	// ID names the connection in logs, in the health report and in the evidence chain.
	ID     string
	Issuer string
	// Discovery is the address of the metadata if it is not the usual one.
	Discovery string
	// ClientID is the name of K02 at the IDM, Redirect the address to which the IDM sends people back.
	ClientID, Redirect string
	// Anchor has the certificates, in PEM, of the only authorities K02 trusts for this IDM.
	Anchor string
	// Scopes are what K02 asks for besides openid.
	Scopes                    []string
	SubjectClaim, GroupsClaim string
}

// Connection is an IDM over which people sign in. It implements signin.IDM.
type Connection struct {
	settings Settings
	signer   jose.Signer
	log      *slog.Logger
	http     *http.Client

	mu sync.Mutex
	// known is what the last reading brought; without it fault says why there is nothing, and since
	// when.
	known *provider
	read  time.Time
	fault error
	since time.Time
}

// Open prepares a connection. The signer has the key by which the IDM knows K02. Run keeps the
// connection alive.
func Open(settings Settings, signer jose.Signer, log *slog.Logger) (*Connection, error) {
	anchors, err := readAnchors(settings.Anchor)
	if err != nil {
		return nil, fmt.Errorf("trust anchor of the connection %q: %w", settings.ID, err)
	}
	if settings.Discovery == "" {
		settings.Discovery = strings.TrimSuffix(settings.Issuer, "/") + "/.well-known/openid-configuration"
	}
	return &Connection{
		settings: settings, signer: signer, log: log.With("provider", settings.ID),
		http:  newClient(anchors),
		fault: errNotYet, since: time.Now(),
	}, nil
}

// newClient returns the pinned channel: TLS 1.3, no authority but the given ones, no redirects.
func newClient(anchors *x509.CertPool) *http.Client {
	return &http.Client{
		Timeout: patience,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: anchors, MinVersion: tls.VersionTLS13},
			IdleConnTimeout: time.Minute,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
	}
}

// readAnchors reads certificates in PEM. Anything else in the text is an error, because an anchor
// that is left out would look like an attack later.
func readAnchors(text string) (*x509.CertPool, error) {
	pool, rest := x509.NewCertPool(), []byte(text)
	for {
		block, after := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, errors.New("not a list of certificates in PEM")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		pool.AddCert(certificate)
		if rest = bytes.TrimSpace(after); len(rest) == 0 {
			return pool, nil
		}
	}
}

// ID implements signin.IDM.
func (c *Connection) ID() string { return c.settings.ID }

// Run reads the metadata and the keys of the IDM again and again until the context ends.
func (c *Connection) Run(ctx context.Context) error {
	for {
		if c.due() {
			// What goes wrong is in the state of the connection and in the log.
			_, _ = c.refresh(ctx)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(again):
		}
	}
}

// due says whether it is time to read again. A reading can also fail in between, when a token names
// an unknown key.
func (c *Connection) due() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fault != nil || time.Since(c.read) >= interval
}

// State returns nil when people can sign in over the connection, and else since when and why not.
func (c *Connection) State() error {
	_, err := c.current()
	return err
}

// current returns what the last reading brought. When it failed, nobody signs in: what an earlier
// reading brought may not be true any more.
func (c *Connection) current() (*provider, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault != nil {
		since := c.since.UTC().Format(time.RFC3339)
		return nil, fmt.Errorf("%w since %s: %w", signin.ErrNoIDM, since, c.fault)
	}
	return c.known, nil
}

// refresh reads the metadata and the keys of the IDM and keeps what came out of it.
func (c *Connection) refresh(ctx context.Context) (*provider, error) {
	found, err := c.fetch(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case err != nil && (c.fault == nil || errors.Is(c.fault, errNotYet)):
		c.log.WarnContext(ctx, "nobody can sign in over this IDM", "error", err)
		c.since = time.Now()
	case err == nil && c.fault != nil:
		c.log.InfoContext(ctx, "people can sign in over this IDM")
	}
	c.known, c.fault, c.read = found, err, time.Now()
	return found, err
}

// fetch asks the IDM for its metadata and its keys.
func (c *Connection) fetch(ctx context.Context) (*provider, error) {
	text, err := c.get(ctx, c.settings.Discovery)
	if err != nil {
		return nil, fmt.Errorf("metadata: %w", err)
	}
	found, err := readProvider(text, c.settings.Issuer)
	if err != nil {
		return nil, fmt.Errorf("metadata: %w", err)
	}
	if text, err = c.get(ctx, found.Keys); err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	if found.keys, err = readKeys(text); err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	return found, nil
}

// get reads a document of the IDM.
func (c *Connection) get(ctx context.Context, address string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	status, text, err := c.ask(request)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("it answers with status %d", status)
	}
	return text, err
}

// ask sends a request to the IDM and returns status and content of the answer.
func (c *Connection) ask(request *http.Request) (int, []byte, error) {
	request.Header.Set("Accept", "application/json")
	return send(c.http, request, maxAnswer)
}

// send sends a request over a pinned channel and returns status and content of the answer. Its errors do
// not name the address, because that of a person has their identifier in it.
func send(channel *http.Client, request *http.Request, limit int) (int, []byte, error) {
	response, err := channel.Do(request)
	if err != nil {
		var untrusted *tls.CertificateVerificationError
		var failed *url.Error
		if errors.As(err, &untrusted) {
			err = fmt.Errorf("%w (%w)", errAnchor, untrusted.Err)
		} else if errors.As(err, &failed) {
			err = failed.Err
		}
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)+1))
	if err == nil && len(text) > limit {
		err = errors.New("its answer is too long")
	}
	return response.StatusCode, text, err
}
