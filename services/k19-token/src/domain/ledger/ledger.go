// Package ledger has the rules for the life of action tokens (K19 LLD 2 to 6): an attempt of a plan step
// gets one token, a token is used once at most, and nothing leads back. The rules know no database; the
// adapter applies them to rows that it has locked.
package ledger

import (
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// State is where a token is in its life.
type State string

// The states of k19.action-token.v1. A token that has expired unused counts as invalid.
const (
	Reserved State = "reserved"
	Consumed State = "consumed"
	Invalid  State = "invalid"
)

// Why there is no token, or why one cannot be used.
var (
	// ErrStepTaken means that the attempt had its token, or that a later attempt has begun.
	ErrStepTaken = errors.New("the attempt of the plan step had its token")
	// ErrUnresolved means that the token of the first attempt can still be used.
	ErrUnresolved = errors.New("the token of the first attempt can still be used")
	// ErrOtherRequest means that an idempotency key comes again with another request.
	ErrOtherRequest = errors.New("the idempotency key belongs to another request")
	// ErrUnknown means that the ledger has no such token.
	ErrUnknown = errors.New("no such token")
	// ErrOver means that a token cannot be used any more.
	ErrOver = errors.New("the token cannot be used any more")
	// ErrExpired means that its time is over. It is one kind of ErrOver.
	ErrExpired = errors.New("the token has expired")
	// ErrMismatch means that a token was issued for other parameters.
	ErrMismatch = errors.New("the token is for other parameters")
)

// Token is a token as the ledger keeps it: its content, never its signed form.
type Token struct {
	revocations.Basis

	Claims tokens.Claims
	// Request names the request the token was made for, and Content is the hash of what it said.
	Request, Content wire.Hash
	// Run is the run of the agent.
	Run wire.ID
	// Reaches is everything by which the token can be revoked.
	Reaches []revocations.Reach
	State   State
	Reason  revocations.Reason
	// Key is the key it was signed with.
	Key string
	// Left says that the token has left K19.
	Left bool
}

// Position is where the ledger stands: its epoch and the number of the last revocation.
type Position struct {
	Epoch, Number int64
	// Chain is the epoch of the evidence chain in which that of the ledger has begun.
	Chain uint64
}

// Open reports whether the token can still be used, or still leave K19.
func (t Token) Open(now time.Time) bool {
	return t.State == Reserved && now.Before(t.Claims.End())
}

// StateAt returns the state at a time.
func (t Token) StateAt(now time.Time) State {
	if t.State == Reserved && !t.Open(now) {
		return Invalid
	}
	return t.State
}

// Admission is what comes out when a request asks for the token of an attempt.
type Admission struct {
	// Token is the one the request goes on with.
	Token Token
	// Known says that an earlier try of the same request has made it.
	Known bool
	// Replaced are open tokens of the step that never left K19. They end, so they never will.
	Replaced []Token
}

// Admit decides about a token beside those that its plan step has already, and those that have the same
// idempotency key.
func Admit(wish Token, others []Token, now time.Time) (Admission, error) {
	for _, each := range others {
		if each.Request == wish.Request {
			return again(wish, each, now)
		}
	}
	made := Admission{Token: wish}
	for _, each := range others {
		attempt := each.Claims.Step.Attempt
		switch {
		case attempt > wish.Claims.Step.Attempt, each.Left && attempt == wish.Claims.Step.Attempt:
			return Admission{}, ErrStepTaken
		case each.Left && each.Open(now):
			return Admission{}, ErrUnresolved
		case !each.Left && each.State == Reserved:
			made.Replaced = append(made.Replaced, each)
		}
	}
	return made, nil
}

// again goes on with the token that an earlier try of the same request has made.
func again(wish, found Token, now time.Time) (Admission, error) {
	if found.Content != wish.Content {
		return Admission{}, ErrOtherRequest
	}
	if !found.Open(now) {
		return Admission{}, found.over()
	}
	return Admission{Token: found, Known: true}, nil
}

// Uses returns what a halt can cover of the token: everything it can be revoked by.
func (t Token) Uses() []halt.Use {
	uses := make([]halt.Use, len(t.Reaches))
	for index, each := range t.Reaches {
		uses[index] = halt.Use{Scope: halt.Scope(each.Scope), Target: each.Target}
	}
	return uses
}

// Signed notes the key that a token was signed with. When the key is locked, the token ends.
func (t Token) Signed(key string) Token {
	reach := revocations.Reach{Scope: revocations.Key, Target: key}
	if !slices.Contains(t.Reaches, reach) {
		t.Reaches = append(slices.Clone(t.Reaches), reach)
	}
	t.Key = key
	return t
}

// Leave lets a signed token out of K19, if nothing has ended it since it was asked for. The epoch is
// the current one; reaching has the revocations that reach the token.
func (t Token) Leave(epoch int64, reaching []revocations.Revocation, now time.Time) (Token, error) {
	switch {
	case t.Key == "":
		return t, errors.New("only a signed token may leave")
	case t.Claims.Epoch != epoch:
		return t, ErrOver
	case !t.Open(now):
		return t, t.over()
	}
	for _, each := range reaching {
		if each.Ends(t.Basis) {
			return t, ErrOver
		}
	}
	t.Left = true
	return t, nil
}

// Use uses the token up for an action with these parameters. A wrong hash does not spoil it.
func (t Token) Use(parameters wire.Hash, now time.Time) (Token, error) {
	switch {
	case !t.Left:
		return t, ErrOver
	case !t.Open(now):
		return t, t.over()
	case t.Claims.Parameters != parameters:
		return t, ErrMismatch
	}
	t.State = Consumed
	return t, nil
}

// End makes an open token invalid.
func (t Token) End(reason revocations.Reason) Token {
	if t.State == Reserved {
		t.State, t.Reason = Invalid, reason
	}
	return t
}

// over returns why a token that is not open cannot be used.
func (t Token) over() error {
	if t.State == Reserved {
		return errors.Join(ErrOver, ErrExpired)
	}
	return ErrOver
}

// NextEpoch returns the number of an epoch that begins now. It is higher than every one that the ledger
// or the evidence chain knows, even if the clock is wrong.
func NextEpoch(known, proven int64, now time.Time) int64 {
	return max(known+1, proven+1, now.Unix())
}
