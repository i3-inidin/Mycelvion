// The order in which a call is carried out, and what a failure means for the gateway.

package calls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// Longest is how long a call may take, however late the deadline of the caller is.
	Longest = 180 * time.Second

	generation, embedding, reranking = "generateAt", "embedAt", "rerankAt"
)

// errTooLong ends a call that has taken the longest time.
var errTooLong = fmt.Errorf("no complete answer within %s", Longest)

// Limited returns a context that ends after the longest time of a call.
func Limited(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, Longest, errTooLong)
}

// Caller carries out calls. It keeps nothing, tries nothing twice and never chooses another model.
type Caller struct {
	// Families are the interfaces that are built, by their names in the catalogue.
	Families    map[string]Family
	Ways        Ways
	Credentials Credentials
	Catalogue   *problem.Catalogue
	// Observe gets how long a call to a provider took and the code with which it ended.
	Observe func(provider, operation, code string, took time.Duration)
}

// Answer is text that a provider has begun to send.
type Answer struct {
	caller   *Caller
	family   Family
	provider string
	stream   io.ReadCloser
	started  time.Time
}

// Open sends a call for text and returns as soon as the provider has accepted it. The context has to
// last until the answer is read.
func (c *Caller) Open(ctx context.Context, call Generation) (*Answer, error) {
	started := time.Now()
	stream, family, err := c.send(ctx, call.Target, func(family Family) (Request, error) {
		return family.Generate(call)
	})
	if err != nil {
		return nil, c.observed(call.Target.Provider, generation, started, err)
	}
	return &Answer{c, family, call.Target.Provider, stream, started}, nil
}

// Read hands on the parts of the answer in order and returns how it ended. Only a complete answer has
// an end.
func (a *Answer) Read(ctx context.Context, send func(Part) error) (End, error) {
	defer func() { _ = a.stream.Close() }()
	end, err := a.family.ReadText(a.stream, send)
	if err != nil {
		err = a.caller.failed(ctx, err)
	}
	return end, a.caller.observed(a.provider, generation, a.started, err)
}

// Embed carries out a call for vectors.
func (c *Caller) Embed(ctx context.Context, call Embedding) (Vectors, error) {
	return exchange[Vectors]{
		operation: embedding, target: call.Target,
		write: func(family Family) (Request, error) { return family.Embed(call) },
		read: func(family Family, answer io.Reader) (Vectors, error) {
			return family.ReadVectors(answer, len(call.Inputs))
		},
	}.with(ctx, c)
}

// Rerank carries out a call for scores.
func (c *Caller) Rerank(ctx context.Context, call Reranking) (Scores, error) {
	return exchange[Scores]{
		operation: reranking, target: call.Target,
		write: func(family Family) (Request, error) { return family.Rerank(call) },
		read: func(family Family, answer io.Reader) (Scores, error) {
			return family.ReadScores(answer, len(call.Documents))
		},
	}.with(ctx, c)
}

// exchange is a call whose answer comes in one piece.
type exchange[Read any] struct {
	operation string
	target    Target
	write     func(Family) (Request, error)
	read      func(Family, io.Reader) (Read, error)
}

// with lets a caller carry out the call.
func (e exchange[Read]) with(ctx context.Context, c *Caller) (Read, error) {
	started := time.Now()
	var read Read
	answer, family, err := c.send(ctx, e.target, e.write)
	if err == nil {
		defer func() { _ = answer.Close() }()
		if read, err = e.read(family, answer); err != nil {
			err = c.failed(ctx, err)
		}
	}
	return read, c.observed(e.target.Provider, e.operation, started, err)
}

// send finds the way to a target, then the credential, and sends the request. A host that is not
// allowed is refused before anything is read from K18.
func (c *Caller) send(
	ctx context.Context, target Target, write func(Family) (Request, error),
) (io.ReadCloser, Family, error) {
	family, built := c.Families[target.Family]
	if !built {
		return nil, nil, c.Catalogue.New("unavailable.not_built")
	}
	way, err := c.Ways.To(target)
	if err != nil {
		return nil, nil, err
	}
	request, err := write(family)
	if err != nil {
		return nil, nil, c.Catalogue.New("invalid.model_input", problem.WithCause(err))
	}
	request, err = c.signedIn(ctx, family, target, request)
	if err != nil {
		return nil, nil, err
	}
	answer, err := way.Send(ctx, request)
	if err != nil {
		return nil, nil, c.refused(target, c.failed(ctx, err))
	}
	return answer, family, nil
}

// signedIn returns the request with the credential for the provider in its header, if there is one.
func (c *Caller) signedIn(ctx context.Context, family Family, target Target, request Request) (Request, error) {
	if target.CredentialRef == "" {
		return request, nil
	}
	value, err := c.Credentials.Value(ctx, target.CredentialRef)
	if err != nil {
		return Request{}, c.failed(ctx, err)
	}
	if strings.ContainsFunc(value, unfit) {
		return Request{}, c.Catalogue.New("unavailable.credential", problem.WithCause(
			fmt.Errorf("%s has characters that no header carries", target.CredentialRef)))
	}
	name, content := family.Credential(value)
	if request.Header == nil {
		request.Header = map[string]string{}
	}
	request.Header[name] = content
	return request, nil
}

// unfit reports a character that a value in a header cannot have, e.g. the end of a line.
func unfit(character rune) bool {
	return character <= ' ' || character > '~'
}

// refused tells the keeper of the credentials when a provider did not take one.
func (c *Caller) refused(target Target, err error) error {
	failure, known := problem.As(err)
	if known && target.CredentialRef != "" && failure.HasReason("unavailable.credential") {
		c.Credentials.Refused(target.CredentialRef)
	}
	return err
}

// failed returns the problem for a call that has not come to its end. What ended the call from outside
// is the reason, whatever the exchange with the provider made of it.
func (c *Caller) failed(ctx context.Context, err error) error {
	ended := context.Cause(ctx)
	if halt, halted := problem.As(ended); halted {
		return halt
	}
	if _, known := problem.As(err); known {
		return err
	}
	reason := "unavailable.provider_failed"
	switch {
	case errors.Is(ended, errTooLong):
		reason = "unavailable.provider_timeout"
	case errors.Is(ended, context.DeadlineExceeded):
		// The time of the caller is over, which says nothing about the provider.
		reason = "unavailable.deadline"
	}
	if ended != nil {
		err = fmt.Errorf("%w: %w", ended, err)
	}
	return c.Catalogue.New(reason, problem.WithCause(err))
}

// observed reports a call that has ended and returns its error.
func (c *Caller) observed(provider, operation string, started time.Time, err error) error {
	code := "ok"
	if failure, known := problem.As(err); known {
		code = failure.Code
	}
	c.Observe(provider, operation, code, time.Since(started))
	return err
}
