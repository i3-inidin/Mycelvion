package signin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// provider is a K02 that knows one address. It keeps the state and the purpose of the last call.
type provider struct {
	state, purpose string
	failure        error
}

// Begin implements signin.Provider.
func (p *provider) Begin(ctx context.Context, _ signin.Wish, state string) (string, signin.Proof, error) {
	call, _ := callctx.From(ctx)
	p.state, p.purpose = state, call.Purpose
	return "https://k02", signin.Proof{Nonce: "once"}, p.failure
}

// attempts remembers the attempts of a test by both of their values.
type attempts map[[2]string]signin.Attempt

// Put implements signin.Attempts.
func (a attempts) Put(_ context.Context, state, browser string, attempt signin.Attempt) error {
	a[[2]string{state, browser}] = attempt
	return nil
}

func TestASignInRemembersWhatItNeeds(t *testing.T) {
	k02, kept, ctx := &provider{}, attempts{}, servicetest.Run(t)
	wish := signin.Wish{Page: "/spaces", Fresh: true}
	address, err := signin.New(k02, kept).Begin(ctx, wish, "browser")
	if err != nil || address != "https://k02" || k02.purpose != "system.sign-in" {
		t.Fatalf("the browser goes to %q, purpose %q, %v", address, k02.purpose, err)
	}
	call, _ := callctx.From(ctx)
	attempt := kept[[2]string{k02.state, "browser"}]
	if attempt.Wish != wish || attempt.Proof.Nonce != "once" || attempt.Run != call.Run {
		t.Errorf("K01 remembers %+v", attempt)
	}
}

func TestNoAttemptThatK02DoesNotKnow(t *testing.T) {
	kept := attempts{}
	away := errors.New("k02 does not answer")
	_, err := signin.New(&provider{failure: away}, kept).Begin(servicetest.Run(t), signin.Wish{Page: "/"}, "browser")
	if !errors.Is(err, away) || len(kept) != 0 {
		t.Errorf("%d attempts, %v", len(kept), err)
	}
}
