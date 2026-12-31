package signin_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// provider is a K02 that knows one address, one code and one person. It keeps the last call.
type provider struct {
	state   string
	call    callctx.Call
	failure error
}

// Begin implements signin.Provider.
func (p *provider) Begin(ctx context.Context, _ signin.Wish, state string) (string, signin.Proof, error) {
	p.call, _ = callctx.From(ctx)
	p.state = state
	return "https://k02", signin.Proof{Nonce: "once"}, p.failure
}

// Redeem implements signin.Provider.
func (p *provider) Redeem(ctx context.Context, code string, proof signin.Proof) (*signin.Arrival, error) {
	p.call, _ = callctx.From(ctx)
	if code != "the code" || proof.Nonce != "once" {
		return nil, signin.ErrStale
	}
	return &signin.Arrival{
		Session:  &session.Session{Person: person, Areas: []wire.Area{"default", "works"}, Area: "default"},
		Identity: "the id_token", Token: &callctx.Token{Subject: person},
	}, nil
}

// attempts remembers the attempts of a test by both of their values.
type attempts map[[2]string]signin.Attempt

// Put implements signin.Attempts.
func (a attempts) Put(_ context.Context, state, browser string, attempt signin.Attempt) error {
	a[[2]string{state, browser}] = attempt
	return nil
}

// Take implements signin.Attempts.
func (a attempts) Take(_ context.Context, state, browser string) (*signin.Attempt, error) {
	key := [2]string{state, browser}
	attempt, found := a[key]
	if !found {
		return nil, nil
	}
	delete(a, key)
	return &attempt, nil
}

// sessions keeps the sessions that begin, in whose name their entries are, and which one has ended.
type sessions struct {
	session.Store
	begun []*session.Session
	names []wire.Pseudonym
	// open is the one that the browser had before.
	open  *session.Session
	ended wire.ID
}

// Find implements session.Store.
func (s *sessions) Find(context.Context, string) (*session.Session, error) { return s.open, nil }

// End implements session.Store.
func (s *sessions) End(_ context.Context, id wire.ID, how session.End) error {
	if how != session.Ended || len(s.begun) != 0 {
		return errors.New("the former session ends first, and because the person signs in anew")
	}
	s.ended = id
	return nil
}

// Add implements session.Store.
func (s *sessions) Add(_ context.Context, _ string, begun *session.Session, identity string) error {
	if identity != "the id_token" {
		return errors.New("no id_token")
	}
	s.begun = append(s.begun, begun)
	return nil
}

// Started implements session.Journal.
func (s *sessions) Started(ctx context.Context, _ *session.Session) error {
	call, _ := callctx.From(ctx)
	s.names = append(s.names, call.Token.Subject)
	return nil
}

// newService returns the service with stand-ins for everything around it.
func newService(k02 *provider, kept attempts, begun *sessions) *signin.Service {
	return signin.New("https://k02", k02, kept, session.New(begun, nil, begun, slog.New(slog.DiscardHandler)))
}

func TestASignInRemembersWhatItNeeds(t *testing.T) {
	k02, kept, ctx := &provider{}, attempts{}, servicetest.Run(t)
	wish := signin.Wish{Page: "/spaces", Fresh: true}
	address, err := newService(k02, kept, &sessions{}).Begin(ctx, wish, "browser", "")
	if err != nil || address != "https://k02" || k02.call.Purpose != "system.sign-in" {
		t.Fatalf("the browser goes to %q, purpose %q, %v", address, k02.call.Purpose, err)
	}
	call, _ := callctx.From(ctx)
	attempt := kept[[2]string{k02.state, "browser"}]
	if attempt.Wish != wish || attempt.Proof.Nonce != "once" || attempt.Run != call.Run || attempt.Former != nil {
		t.Errorf("K01 remembers %+v", attempt)
	}
}

func TestNoAttemptThatK02DoesNotKnow(t *testing.T) {
	kept := attempts{}
	away := errors.New("k02 does not answer")
	service := newService(&provider{failure: away}, kept, &sessions{})
	_, err := service.Begin(servicetest.Run(t), signin.Wish{Page: "/"}, "browser", "")
	if !errors.Is(err, away) || len(kept) != 0 {
		t.Errorf("%d attempts, %v", len(kept), err)
	}
}
