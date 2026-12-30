// Package authorities asks the time-stamping authorities that the operator has chosen (RFC 3161 over
// HTTP). All it tells them is a hash.
package authorities

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// limit bounds one question, from the connection to the last byte of the answer.
const limit = 10 * time.Second

// Authority is a time-stamping service that the operator has chosen.
type Authority struct {
	Address *url.URL
	// Anchor has the authorities whose word counts for the TLS certificate of the service. Without it none
	// counts, so it is needed for https.
	Anchor *x509.CertPool
}

// Authorities implements stamps.Authority.
type Authorities struct {
	services []service
	trusted  *timestamp.Authorities
}

// service is an authority with a connection of its own.
type service struct {
	address *url.URL
	http    *http.Client
}

// New returns the authorities that are asked, in their order. A time stamp counts only with a certificate
// that is trusted.
func New(chosen []Authority, trusted *timestamp.Authorities) *Authorities {
	made := &Authorities{trusted: trusted}
	for _, each := range chosen {
		made.services = append(made.services, service{each.Address, newClient(each.Anchor)})
	}
	return made
}

// newClient returns the way to one service.
func newClient(anchor *x509.CertPool) *http.Client {
	if anchor == nil {
		anchor = x509.NewCertPool() // otherwise everybody would count whom the system trusts
	}
	return &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{RootCAs: anchor, MinVersion: tls.VersionTLS13},
		},
		Timeout: limit,
		// The operator has chosen who is asked, and not somebody that one points to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Stamp implements stamps.Authority. It asks one after the other until a time stamp comes, and returns
// what every one of them has said if none does.
func (a *Authorities) Stamp(ctx context.Context, text []byte) (stamps.Stamp, error) {
	if len(a.services) == 0 {
		return stamps.Stamp{}, errors.New("no authority for time stamps is set")
	}
	var failures []error
	for _, each := range a.services {
		stamp, err := a.ask(ctx, each, text)
		if err == nil {
			return stamps.Stamp{
				Provider: each.address.Hostname(), Token: stamp.Token, Time: wire.At(stamp.Time),
			}, nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", each.address.Hostname(), err))
	}
	return stamps.Stamp{}, errors.Join(failures...)
}

// ask asks one authority.
func (a *Authorities) ask(ctx context.Context, of service, text []byte) (timestamp.Stamp, error) {
	query, err := timestamp.NewQuery(text)
	if err != nil {
		return timestamp.Stamp{}, err
	}
	question, err := query.Question()
	if err != nil {
		return timestamp.Stamp{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, of.address.String(), bytes.NewReader(question))
	if err != nil {
		return timestamp.Stamp{}, err
	}
	request.Header.Set("Content-Type", timestamp.QuestionType)
	response, err := of.http.Do(request)
	if err != nil {
		if failure, ok := errors.AsType[*url.Error](err); ok {
			err = failure.Err // without the address, of which the host name is enough
		}
		return timestamp.Stamp{}, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return timestamp.Stamp{}, fmt.Errorf("%w: status %d", stamps.ErrOutage, response.StatusCode)
	}
	answer, err := io.ReadAll(io.LimitReader(response.Body, timestamp.MaxAnswer+1))
	if err != nil {
		return timestamp.Stamp{}, err
	}
	if len(answer) > timestamp.MaxAnswer {
		return timestamp.Stamp{}, fmt.Errorf("%w: it has more than %d bytes", stamps.ErrOutage, timestamp.MaxAnswer)
	}
	stamp, err := query.Read(answer, a.trusted)
	if err != nil {
		return timestamp.Stamp{}, fmt.Errorf("%w: %w", stamps.ErrOutage, err)
	}
	return stamp, nil
}
