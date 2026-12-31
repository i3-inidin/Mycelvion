// The Problem type and the chain from an answer back to the origin of the error (ADR-0042, 1).

package problem

import (
	"errors"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxHops bounds the chain, as common.yaml does; a longer chain means components call in a circle.
const maxHops = 16

// Class is the only part of an error that leaves the installation (interface catalogue 5).
type Class string

// The classes of common.yaml.
const (
	Forbidden   Class = "forbidden"
	Halted      Class = "halted"
	Invalid     Class = "invalid"
	Unavailable Class = "unavailable"
	Conflict    Class = "conflict"
	Internal    Class = "internal"
)

// Origin is the first cause of an error that was passed on.
type Origin struct {
	Code     string            `json:"code"`
	Evidence *wire.EvidenceRef `json:"evidence,omitempty"`
}

// Hop is one component that failed on the way back, as its caller saw it.
type Hop struct {
	Component string `json:"component"`
	Operation string `json:"operation"`
	Code      string `json:"code"`
}

// Problem is an error as it travels between components (common.yaml, Problem). It is created by a
// Catalogue or read from an answer.
type Problem struct {
	Type      string            `json:"type"`
	Title     string            `json:"title"`
	Status    int               `json:"status"`
	Detail    string            `json:"detail,omitempty"`
	Code      string            `json:"code"`
	Class     Class             `json:"class,omitempty"`
	Retryable bool              `json:"retryable"`
	Evidence  *wire.EvidenceRef `json:"evidence,omitempty"`
	Origin    *Origin           `json:"origin,omitempty"`
	Hops      []Hop             `json:"hops,omitempty"`

	// RetryAfter travels as the HTTP header Retry-After, not in the body.
	RetryAfter time.Duration `json:"-"`
	// Run is the run in which the error occurred, for a form of the error that names it to a person. It
	// never travels in the body. A handler sets it only when it has gone on with an earlier run than that
	// of its request.
	Run wire.ID `json:"-"`
	// Provider is the workload of the component whose failure led to the problem, e.g. k13 or k18-database;
	// empty when the reason is the component's own. It never travels: the caller learns the way of an error
	// from Hops, and those exist only when the provider has answered.
	Provider string `json:"-"`

	cause error
}

// Error implements error. The text is for logs: it holds the code and the exact cause.
func (p *Problem) Error() string {
	if p.cause != nil {
		return p.Code + ": " + p.cause.Error()
	}
	if p.Detail != "" {
		return p.Code + ": " + p.Detail
	}
	return p.Code
}

// Unwrap returns the exact cause, which never travels.
func (p *Problem) Unwrap() error {
	return p.cause
}

// HasReason reports whether the code is a given <class>.<reason>, whatever the component.
func (p *Problem) HasReason(reason string) bool {
	_, own, _ := strings.Cut(p.Code, ".")
	return own == reason
}

// First returns the origin of the error: the recorded one, or this problem itself.
func (p *Problem) First() Origin {
	if p.Origin != nil {
		return *p.Origin
	}
	return Origin{Code: p.Code, Evidence: p.Evidence}
}

// Option sets an optional part of a new problem.
type Option func(*Problem)

// WithCause records the exact cause for logs and evidence; it is never sent.
func WithCause(err error) Option {
	return func(p *Problem) { p.cause = err }
}

// WithDetail sets a text for the caller. It must not contain content, names, or the reason of a
// denial (interface catalogue 5).
func WithDetail(detail string) Option {
	return func(p *Problem) { p.Detail = detail }
}

// WithEvidence refers to the entry that records the error in the evidence chain.
func WithEvidence(ref wire.EvidenceRef) Option {
	return func(p *Problem) { p.Evidence = &ref }
}

// WithRetryAfter tells the caller how long to wait before a repeat can succeed.
func WithRetryAfter(wait time.Duration) Option {
	return func(p *Problem) { p.RetryAfter = wait }
}

// WithProvider names the component whose failure led to the new problem, e.g. one that did not answer.
func WithProvider(workload string) Option {
	return func(p *Problem) { p.Provider = workload }
}

// Via records that the new problem exists because a provider answered with received: the origin is
// kept, and the provider's operation and code become the newest hop.
func Via(component, operation string, received *Problem) Option {
	return func(p *Problem) {
		p.Provider = component
		origin := received.First()
		p.Origin = &origin
		hops := append([]Hop{}, received.Hops...)
		hops = append(hops, Hop{Component: component, Operation: operation, Code: received.Code})
		if len(hops) > maxHops {
			hops = hops[:maxHops]
		}
		p.Hops = hops
		p.cause = received
	}
}

// Lacking returns the problems inside an error that name the component whose failure they tell: without
// whom something does not work, and with which code.
func Lacking(err error) []*Problem {
	if found, is := err.(*Problem); is && found.Provider != "" {
		return []*Problem{found}
	}
	switch wrapping := err.(type) {
	case interface{ Unwrap() error }:
		return Lacking(wrapping.Unwrap())
	case interface{ Unwrap() []error }:
		var all []*Problem
		for _, each := range wrapping.Unwrap() {
			all = append(all, Lacking(each)...)
		}
		return all
	}
	return nil
}

// As returns the problem inside an error, if there is one.
func As(err error) (*Problem, bool) {
	var found *Problem
	if errors.As(err, &found) {
		return found, true
	}
	return nil, false
}
