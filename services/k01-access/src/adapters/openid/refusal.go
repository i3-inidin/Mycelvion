// What K01 makes of an answer of K02 that is none: the way back to the origin stays (ADR-0042).

package openid

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
)

// notBegun returns the problem of a sign-in that K02 does not begin. If the address names a connection that
// K02 does not have, trying again does not help the person, but another link does. K02 has a code of its own
// for that. Everything else that it calls invalid, such as a redirect address that it does not know, is a
// fault of the installation.
func (p *Provider) notBegun(ctx context.Context, asked time.Time, err error) error {
	if said := answerOf(err); said != nil && said.HasReason("invalid.connection") {
		return p.instead("invalid.connection", err)
	}
	return p.refused(ctx, asked, err)
}

// refused returns the problem of a request that K02 does not carry out. What K02 says in its problem counts
// before the word of OAuth, which is the same for a halt, for the end of its time and for everything else that
// passes. If K02 refuses the request, the two configurations do not fit, and the log says what K02 has against
// it. The person can only try later, and no stranger can fill the evidence chain with it.
func (p *Provider) refused(ctx context.Context, asked time.Time, err error) error {
	said, word := answerOf(err), tokens.Refusal(err)
	switch {
	case said != nil && said.HasReason("unavailable.deadline"):
		return p.tooLate(ctx, asked, err)
	case word == "":
		return err
	case said != nil && said.Class == problem.Halted:
		return p.instead("halted.provider", err)
	}
	return p.instead("unavailable.provider", fmt.Errorf("k02 refuses a request of %s: %s: %w", self, word, err))
}

// tooLate gives the silence of K02 one code. K02 knows how long K01 waits for it, so either of them can be the
// first to notice that the time is over. For K01 both mean that K02 has not answered. The deadline as a reason
// says that the run of K01 had no time left, and the administrator looks for a slow step in it. That is only
// true when the run has given K02 less time than K01 usually waits.
func (p *Provider) tooLate(ctx context.Context, asked time.Time, err error) error {
	if end, limited := ctx.Deadline(); limited && end.Before(asked.Add(p.endpoint.Calls.Timeout())) {
		return p.instead("unavailable.deadline", err)
	}
	return p.instead("halted.provider", err)
}

// denied returns the problem of a code or a session for which K02 gives nothing. K02 does not say why, but its
// problem names the entry in the evidence chain that does.
func (p *Provider) denied(err error) error {
	return p.instead("forbidden.denied", err)
}

// instead returns a problem with another reason than the client gives. What the client knows about the way back
// to the origin stays.
func (p *Provider) instead(reason string, err error) error {
	made := p.catalogue.New(reason, problem.WithProvider("k02"), problem.WithCause(err))
	if own, isProblem := problem.As(err); isProblem {
		made.Origin, made.Hops = own.Origin, own.Hops
	}
	return made
}

// answerOf returns the problem with which K02 has answered, also when it is inside an error of OAuth, or nil.
func answerOf(err error) *problem.Problem {
	if received, answered := client.Received(err); answered {
		return received
	}
	var refusal *client.Declared
	if errors.As(err, &refusal) {
		return refusal.Problem
	}
	return nil
}
