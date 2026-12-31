package declaration_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// declared lets the world know a declaration of the agent in a state.
func (w *world) declared(state declaration.State) *declaration.Declaration {
	w.known = &declaration.Declaration{
		ID: wire.NewID(), State: state, Principal: anna, Acting: clerk, Area: "finance", Until: noon,
		StepEnds: noon.Add(time.Minute),
	}
	if state == declaration.Allowed {
		w.known.Reservation = wire.NewID()
		w.known.Token = declaration.Token{ID: wire.NewID(), Expires: noon.Add(time.Minute)}
	}
	w.asked = nil
	return w.known
}

// withdraw lets somebody take the known declaration back.
func (w *world) withdraw(by *callctx.Token) error {
	return w.desk.Withdraw(w.t.Context(), w.known.ID, by)
}

func TestWhatIsStillOpenCanBeWithdrawn(t *testing.T) {
	made := newWorld(t)
	for state, steps := range map[declaration.State][]string{
		declaration.Open:      {"declaration", "withdraw"},
		declaration.Referred:  {"declaration", "withdraw"},
		declaration.Confirmed: {"declaration", "withdraw"},
		// The token ends before anything else, and K16 gets its room back at last.
		declaration.Allowed:   {"declaration", "revoke", "withdraw", "release"},
		declaration.Withdrawn: {"declaration"},
	} {
		made.declared(state)
		if err := made.withdraw(token()); err != nil {
			t.Errorf("%s: %v", state, err)
		}
		if !slices.Equal(made.asked, steps) {
			t.Errorf("%s: %q instead of %q", state, made.asked, steps)
		}
	}
}

func TestWhatHasEndedCannotBeWithdrawn(t *testing.T) {
	made := newWorld(t)
	refused := func(name string, wanted error, by *callctx.Token) {
		t.Helper()
		if err := made.withdraw(by); !errors.Is(err, wanted) {
			t.Errorf("%s: %v", name, err)
		}
		if made.wasAsked("withdraw") || made.wasAsked("release") {
			t.Errorf("%s: %q", name, made.asked)
		}
	}
	for _, state := range []declaration.State{
		declaration.Denied, declaration.Rejected, declaration.Executed, declaration.Expired,
	} {
		made.declared(state)
		refused(string(state), declaration.ErrState, token())
	}
	made.declared(declaration.Open).Until = noon.Add(time.Second)
	refused("while it is being decided", declaration.ErrBusy, token())
	made.declared(declaration.Open).StepEnds = noon
	refused("open after the end of the attempt", declaration.ErrState, token())
	made.declared(declaration.Allowed).Token.Expires = noon
	refused("after the end of the token", declaration.ErrState, token())
	made.declared(declaration.Allowed)
	made.used = true
	refused("after its execution", declaration.ErrState, token())
	made.declared(declaration.Referred)
	stranger := token()
	stranger.Actor.Subject = "a-01h2xcejqtf2nbrexx3vqjhp52"
	refused("by another agent", declaration.ErrUnknown, stranger)
}

func TestAnActionTokenThatCannotBeRevokedKeepsTheDeclaration(t *testing.T) {
	made, lost := newWorld(t), errors.New("k19 does not answer")
	made.declared(declaration.Allowed)
	made.failures["revoke"] = lost
	if err := made.withdraw(token()); !errors.Is(err, lost) || made.wasAsked("withdraw") {
		t.Errorf("%v after %q", err, made.asked)
	}
}
