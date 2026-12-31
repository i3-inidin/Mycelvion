// What K01 makes of an answer of K02 that is none: the way back to the origin stays (ADR-0042).

package openid

import (
	"cmp"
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
// for that.
func (p *Provider) notBegun(ctx context.Context, asked time.Time, err error) error {
	if said := answerOf(err); said != nil && said.HasReason("invalid.connection") {
		return p.instead("invalid.connection", err)
	}
	return p.refused(ctx, asked, err)
}

// refused returns the problem of a request that K02 does not carry out. What K02 says in its problem counts
// before the word of OAuth, which is the same for a halt, for the end of its time and for everything else that
// passes. An answer without such a word is one of the client, which knows what it means. Only a refusal is
// different: K02 has no word when K01 may not call the operation at all, and the client takes that for a denial
// of the person. K02 refuses K01 here because the two configurations do not fit, such as with a redirect
// address that it does not know. Waiting does not help, so somebody has to look at it, and the log says what
// K02 has against the request. No stranger can fill the evidence chain with it.
func (p *Provider) refused(ctx context.Context, asked time.Time, err error) error {
	said, word := answerOf(err), tokens.Refusal(err)
	switch {
	case said != nil && said.HasReason("unavailable.deadline"):
		return p.tooLate(ctx, asked, err)
	case word == "" && (said == nil || said.Class != problem.Forbidden):
		return err
	case said != nil && said.Class == problem.Halted:
		return p.instead("halted.provider", err)
	case word == "temporarily_unavailable":
		return p.instead("unavailable.provider", err)
	}
	refused := fmt.Errorf("k02 refuses a request of %s: %s: %w", self, cmp.Or(word, "not allowed at all"), err)
	return p.instead("unavailable.configuration", refused)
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

// isDenial reports whether K02 gives nothing for a code or a session. If its problem says that it is halted or
// cannot answer, nothing is decided, whatever the word of OAuth is.
func isDenial(err error) bool {
	said := answerOf(err)
	return tokens.Refusal(err) == "invalid_grant" && (said == nil || said.Class == problem.Forbidden)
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
