// Package program calls the programs of the knowledge layer that are not ours: the store for originals,
// both indexes and the extraction of text. Each stands behind a companion that has a certificate with the
// name of the program (K18 LLD 5.1) and passes HTTP on.
package program

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	// largest is the largest answer that is read. The companion takes no larger request either.
	largest = 64 << 20
	// watchPause lies between two checks of a program, and watchTime bounds one.
	watchPause = 10 * time.Second
	watchTime  = 5 * time.Second
)

// Program is one of these programs as a unit sees it.
type Program struct {
	name, address string
	calls         *http.Client
	problems      *problem.Catalogue

	mu    sync.Mutex
	fault error
}

// Request is a request to a program.
type Request struct {
	Method string
	// Path has the form it has in a URL and can end with a query.
	Path   string
	Header map[string]string
	Body   []byte
	// Time bounds the request; the deadline of the run can be earlier.
	Time time.Duration
	// Sign adds what proves the right to use the program, if it asks for that.
	Sign func(request *http.Request)
}

// Answer is what a program answers, whatever its status.
type Answer struct {
	Status int
	Body   []byte
}

// Open returns the program with this name, e.g. k09-search. Its address is in the setting with the name
// of the program, e.g. K09_SEARCH_ADDRESS. Without an address the unit starts, and every request fails.
func Open(base *unit.Base, name string) *Program {
	made := &Program{name: name, problems: base.Catalogue}
	setting := strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_ADDRESS"
	if base.Settings.Optional(setting, "") == "" {
		return made
	}
	made.address = base.Settings.Address(setting)
	made.calls = &http.Client{
		Transport: base.Identity.Transport(name),
		// A program never sends its caller to another place.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return made
}

// Known reports whether the unit has the address of the program.
func (p *Program) Known() bool { return p.calls != nil }

// Watch checks the program again and again while the unit runs, and tells the health of the unit what is
// wrong. The unit goes on with everything that works without the program, so this is a notice.
func (p *Program) Watch(base *unit.Base, check func(ctx context.Context) error) {
	base.Health.AddNotice(p.name, func() error {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.fault
	})
	base.Go("watch over "+p.name, func(ctx context.Context) error {
		for {
			p.look(ctx, check)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(watchPause):
			}
		}
	})
}

// look checks the program once and keeps the result.
func (p *Program) look(ctx context.Context, check func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(ctx, watchTime)
	defer cancel()
	found := check(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fault = found
}

// Call sends a request and returns the answer. No answer, one that is too large, and the message that the
// program has too much to do are errors.
func (p *Program) Call(ctx context.Context, wanted Request) (*Answer, error) {
	if !p.Known() {
		return nil, p.Failed(ctx, errors.New("no address is set"))
	}
	bounded, cancel := context.WithTimeout(ctx, wanted.Time)
	defer cancel()
	request, err := http.NewRequestWithContext(
		bounded, wanted.Method, p.address+wanted.Path, bytes.NewReader(wanted.Body))
	if err != nil {
		return nil, p.problems.New("internal.unexpected", problem.WithCause(err))
	}
	for name, value := range wanted.Header {
		request.Header.Set(name, value)
	}
	if wanted.Sign != nil {
		wanted.Sign(request)
	}
	response, err := p.calls.Do(request)
	if err != nil {
		return nil, p.Failed(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, largest+1))
	switch {
	case err != nil:
		return nil, p.Failed(ctx, err)
	case len(body) > largest:
		return nil, p.Unusable(fmt.Errorf("an answer of more than %d bytes", largest))
	case response.StatusCode == http.StatusTooManyRequests:
		return nil, p.problems.New("unavailable.overloaded", problem.WithCause(errors.New(p.name)))
	}
	return &Answer{response.StatusCode, body}, nil
}

// Refused reports an answer that is not the one that was asked for. A server error means that the program
// does not work at the moment, and 429 that it has too much to do. With any other status it has not taken
// the request, and would not take it again either.
func (p *Program) Refused(ctx context.Context, status int, reason string) error {
	err := fmt.Errorf("status %d, %s", status, reason)
	if status >= http.StatusInternalServerError || status == http.StatusTooManyRequests {
		return p.Failed(ctx, err)
	}
	return p.Unusable(err)
}

// Unusable reports that a program works, but that nothing can be done with its answer to this request.
func (p *Program) Unusable(err error) error {
	return p.problems.New("internal.bad_response", problem.WithCause(fmt.Errorf("%s: %w", p.name, err)))
}

// Failed reports that a program did not do what it was asked for. The reason goes to the log only.
func (p *Program) Failed(ctx context.Context, err error) error {
	code := "unavailable.provider"
	if call, inRun := callctx.From(ctx); inRun && !call.Deadline.IsZero() && !time.Now().Before(call.Deadline) {
		code = "unavailable.deadline"
	}
	return p.problems.New(code, problem.WithCause(fmt.Errorf("%s: %w", p.name, err)))
}
