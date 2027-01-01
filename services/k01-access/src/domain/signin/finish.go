// The return of the browser from K02.

package signin

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// Return is what a browser brings back from K02 (RFC 6749, 4.1.2; RFC 9207).
type Return struct {
	State  string
	Issuer string
	Code   string
	// Error is why there is no code, and Class says more about it, if K02 can: halted.
	Error, Class string
}

// Next is where a browser goes after its return.
type Next struct {
	Address string
	// Session is the value that opens the new session. It is empty when the browser goes back to K02,
	// because the person has to sign in at the IDM anew.
	Session string
	// Run is that of the sign-in. It is there as soon as K01 has recognised the browser, whatever
	// happens then.
	Run wire.ID
	// Connection is the one that the sign-in named, if any. It is there as soon as Run is.
	Connection string
}

// Finish ends a sign-in. An attempt is good once, so nobody can go on with it a second time.
func (s *Service) Finish(ctx context.Context, came Return, browser string) (Next, error) {
	call, _ := callctx.From(ctx)
	before, cancel := within(ctx, call.Run, nil)
	defer cancel()
	attempt, err := s.attempts.Take(before, came.State, browser)
	if err != nil {
		return Next{}, err
	}
	if attempt == nil {
		return Next{}, ErrStale
	}
	ctx, cancel = within(ctx, attempt.Run, nil)
	defer cancel()
	next, err := s.goOn(ctx, attempt, came, browser)
	next.Run, next.Connection = attempt.Run, attempt.Wish.Connection
	return next, err
}

// goOn decides by the answer of K02 where the browser goes.
func (s *Service) goOn(ctx context.Context, attempt *Attempt, came Return, browser string) (Next, error) {
	if came.Issuer != s.issuer {
		return Next{}, ErrStale
	}
	switch came.Error {
	case "":
		return s.arrive(ctx, attempt, came.Code)
	case "login_required":
		if attempt.Wish.Fresh {
			return Next{}, ErrRefused
		}
		again := attempt.Wish
		again.Fresh = true
		address, err := s.begin(ctx, again, browser, attempt.Former)
		return Next{Address: address}, err
	case "access_denied":
		return Next{}, ErrRefused
	case "temporarily_unavailable":
		if came.Class == "halted" {
			return Next{}, ErrHalted
		}
		return Next{}, ErrAway
	case "server_error":
		return Next{}, ErrUnusable
	}
	return Next{}, ErrStale
}

// arrive begins the session of the person for whom the code stands. The one before it ends first, so a
// browser never has two of them.
func (s *Service) arrive(ctx context.Context, attempt *Attempt, code string) (Next, error) {
	if code == "" {
		return Next{}, ErrStale
	}
	arrival, err := s.provider.Redeem(ctx, code, attempt.Proof)
	if err != nil {
		return Next{}, err
	}
	arrival.Session.Run, arrival.Session.Connection = attempt.Run, attempt.Wish.Connection
	if former := attempt.Former; former != nil {
		if err := s.sessions.End(ctx, former.Session, session.Ended); err != nil {
			return Next{}, err
		}
		if slices.Contains(arrival.Session.Areas, former.Area) {
			arrival.Session.Area = former.Area
		}
	}
	ctx, cancel := within(ctx, attempt.Run, arrival.Token)
	defer cancel()
	value, err := s.sessions.Start(ctx, arrival.Session, arrival.Identity)
	if err != nil {
		return Next{}, err
	}
	return Next{Address: attempt.Wish.Page, Session: value}, nil
}
