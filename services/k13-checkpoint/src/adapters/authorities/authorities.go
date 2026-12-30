// Package authorities asks the time-stamping authorities that the operator has chosen (RFC 3161 over
// HTTP). All it tells them is a hash.
package authorities

import (
	"bytes"
	"context"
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

// Authorities implements stamps.Authority.
type Authorities struct {
	addresses []*url.URL
	trusted   *timestamp.Authorities
	http      *http.Client
}

// New returns the authorities at these addresses. A time stamp counts only with a certificate that is
// trusted.
func New(addresses []*url.URL, trusted *timestamp.Authorities) *Authorities {
	return &Authorities{addresses, trusted, &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true}, Timeout: limit,
		// The operator has chosen who is asked, and not somebody that one points to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Stamp implements stamps.Authority. It asks one after the other until a time stamp comes, and returns
// what every one of them has said if none does.
func (a *Authorities) Stamp(ctx context.Context, text []byte) (stamps.Stamp, error) {
	if len(a.addresses) == 0 {
		return stamps.Stamp{}, errors.New("no authority for time stamps is set")
	}
	var failures []error
	for _, address := range a.addresses {
		stamp, err := a.ask(ctx, address, text)
		if err == nil {
			return stamps.Stamp{
				Provider: address.Hostname(), Token: stamp.Token, Time: wire.At(stamp.Time),
			}, nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", address.Hostname(), err))
	}
	return stamps.Stamp{}, errors.Join(failures...)
}

// ask asks one authority.
func (a *Authorities) ask(ctx context.Context, address *url.URL, text []byte) (timestamp.Stamp, error) {
	query, err := timestamp.NewQuery(text)
	if err != nil {
		return timestamp.Stamp{}, err
	}
	question, err := query.Question()
	if err != nil {
		return timestamp.Stamp{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address.String(), bytes.NewReader(question))
	if err != nil {
		return timestamp.Stamp{}, err
	}
	request.Header.Set("Content-Type", timestamp.QuestionType)
	response, err := a.http.Do(request)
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
