// Tests of the way of a person through K02 (K02 LLD part 4, 3): each rule has a case that breaks it.

package signin_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

func TestAPersonGetsToTheClient(t *testing.T) {
	bench := newBench(t)
	wanted := request()
	wanted.Scope, wanted.Redirect = tokens.NewScope("read:model"), home+"?again=1"
	step, err := bench.finish(bench.begin(wanted))
	if err != nil || step.Failure != nil {
		t.Fatalf("back from the IDM: %+v, %v", step, err)
	}
	code := bench.answer(step).Get("code")
	var granted signin.Grant
	if found, err := bench.Take(t.Context(), signin.ForCode, code, &granted); !found || err != nil {
		t.Fatalf("the code leads to nothing: %v", err)
	}
	expected := signin.Grant{
		Person: person, SignedIn: granted.SignedIn, Class: "1", Methods: []string{"pwd"},
		Client: "s-k01-web", Redirect: wanted.Redirect, Nonce: wanted.Nonce, Scope: wanted.Scope,
		Challenge: wanted.Challenge, Key: wanted.Key, Assertion: bench.said.Assertion,
	}
	if !granted.SignedIn.Equal(bench.said.SignedIn) || !reflect.DeepEqual(granted, expected) {
		t.Errorf("the code stands for %+v", granted)
	}
	if !slices.Equal(bench.outcomes, []signin.Outcome{{Connection: "staff", Principal: person}}) {
		t.Errorf("recorded %+v", bench.outcomes)
	}
	if len(bench.runs) != 1 || !bench.runs[step.Run] {
		t.Errorf("the sign-in belongs to %d runs", len(bench.runs))
	}
}

func TestAClientGetsOnlyWhatIsRegistered(t *testing.T) {
	bench := newBench(t)
	for name, test := range map[string]struct {
		unit   string
		change func(wanted *signin.Request)
		answer string
	}{
		"another unit":   {"k01-front", func(*signin.Request) {}, signin.InvalidClient},
		"unknown client": {"k05", func(r *signin.Request) { r.Client = "s-k05" }, signin.InvalidClient},
		"longer address": {"k01-web", func(r *signin.Request) { r.Redirect += "/x" }, "invalid_request"},
		"other case": {"k01-web", func(r *signin.Request) { r.Redirect = strings.ToUpper(home) },
			"invalid_request"},
		"wider scope": {"k01-web", func(r *signin.Request) {
			r.Scope = tokens.NewScope("read:knowledge", "write:knowledge")
		}, "invalid_scope"},
		"no such IDM": {"k01-web", func(r *signin.Request) { r.Connection = "partners" }, "invalid_request"},
	} {
		wanted := request()
		test.change(&wanted)
		_, err := bench.Push(bench.inRun("chat.answer"), test.unit, wanted)
		var fault *signin.Fault
		if !errors.As(err, &fault) || fault.Answer != test.answer {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(bench.tickets) != 0 {
		t.Errorf("%d requests are kept", len(bench.tickets))
	}
}

func TestWithoutAConnectionNobodySignsIn(t *testing.T) {
	bench := newBench(t)
	clients, err := signin.NewClients(signin.Client{
		Name: "k01-web", Redirects: []string{home}, Scope: tokens.NewScope("read:knowledge"),
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := signin.NewProvider(signin.Settings{Address: address, Clients: clients, Tickets: bench})
	if _, err := provider.Push(bench.inRun("chat.answer"), "k01-web", request()); !errors.Is(err, signin.ErrNoIDM) {
		t.Errorf("error %v", err)
	}
}

func TestEveryValueIsGoodOnce(t *testing.T) {
	bench := newBench(t)
	uri, err := bench.Push(bench.inRun("chat.answer"), "k01-web", request())
	if err != nil {
		t.Fatal(err)
	}
	stale := func(what string, step *signin.Step, err error) {
		t.Helper()
		if !errors.Is(err, signin.ErrStale) || step != nil {
			t.Errorf("%s: %+v, %v", what, step, err)
		}
	}
	anonymous := bench.inRun("system.anonymous")
	if _, err := bench.Begin(anonymous, "s-k01-web", uri, browser); err != nil {
		t.Fatal(err)
	}
	step, err := bench.Begin(anonymous, "s-k01-web", uri, browser)
	stale("a request for the second time", step, err)
	state := bench.asked.State
	if _, err := bench.finish(state); err != nil {
		t.Fatal(err)
	}
	step, err = bench.finish(state)
	stale("a state for the second time", step, err)

	if uri, err = bench.Push(bench.inRun("chat.answer"), "k01-web", request()); err != nil {
		t.Fatal(err)
	}
	step, err = bench.Begin(anonymous, "s-k01-front", uri, browser)
	stale("the request of another client", step, err)
	if len(bench.outcomes) != 1 {
		t.Errorf("recorded %+v", bench.outcomes)
	}
}

func TestOnlyTheBrowserThatBeganCanGoOn(t *testing.T) {
	for _, other := range []string{"", "another browser"} {
		bench := newBench(t)
		step, err := bench.Finish(bench.inRun("system.anonymous"), signin.Return{
			Connection: "staff", State: bench.begin(request()), Browser: other,
		})
		var refusal *signin.Refusal
		if step != nil || !errors.As(err, &refusal) || refusal.Reason != signin.OtherBrowser ||
			refusal.Evidence.Sequence != 1 {
			t.Errorf("%q: %+v, %v", other, step, err)
		}
		want := []signin.Outcome{{Connection: "staff", Principal: "s-k01-web", Reason: signin.OtherBrowser}}
		if !slices.Equal(bench.outcomes, want) {
			t.Errorf("recorded %+v", bench.outcomes)
		}
	}
}

func TestWhoDoesNotGetIn(t *testing.T) {
	for name, test := range map[string]struct {
		change    func(bench *bench)
		answer    string
		reason    signin.Reason
		principal wire.Pseudonym
	}{
		"refused by the IDM": {func(b *bench) { b.noAnswer = signin.Refuse(signin.ByIDM, nil) },
			"access_denied", signin.ByIDM, "s-k01-web"},
		"bad token": {func(b *bench) { b.noAnswer = signin.Refuse(signin.BadToken, nil) },
			"server_error", signin.BadToken, "s-k01-web"},
		"too long ago": {func(b *bench) { b.noAnswer = signin.Refuse(signin.SignInTime, nil) },
			"login_required", signin.SignInTime, "s-k01-web"},
		"stranger": {func(b *bench) { b.known, b.noPerson = nil, directory.ErrNotAllowed },
			"access_denied", signin.NotAllowed, "s-k01-web"},
		"left the group": {func(b *bench) { b.noPerson = directory.ErrNotAllowed },
			"access_denied", signin.NotAllowed, person},
		"suspended": {func(b *bench) { b.noPerson = directory.ErrInactive },
			"access_denied", signin.Inactive, person},
		"no area": {func(b *bench) { b.noPerson = directory.ErrNoArea },
			"access_denied", signin.NoArea, person},
		"too many groups": {func(b *bench) { b.noPerson = directory.ErrUnusable },
			"server_error", signin.Unusable, person},
		"signed in before the end": {func(b *bench) { b.known.RevokedBefore = time.Now().Add(time.Second) },
			"login_required", signin.CutOff, person},
	} {
		bench := newBench(t)
		state := bench.begin(request())
		test.change(bench)
		step, err := bench.finish(state)
		if err != nil || step.Failure == nil {
			t.Errorf("%s: %+v, %v", name, step, err)
			continue
		}
		if answer := bench.answer(step); answer.Get("error") != test.answer || answer.Has("code") {
			t.Errorf("%s: the client gets %v", name, answer)
		}
		want := []signin.Outcome{{Connection: "staff", Principal: test.principal, Reason: test.reason}}
		if !slices.Equal(bench.outcomes, want) || len(bench.tickets) != 0 {
			t.Errorf("%s: recorded %+v, %d codes", name, bench.outcomes, len(bench.tickets))
		}
	}
}

func TestTheAnswerOfAnotherConnectionIsRefused(t *testing.T) {
	bench := newBench(t)
	step, err := bench.Finish(bench.inRun("system.anonymous"), signin.Return{
		Connection: "partners", State: bench.begin(request()), Browser: browser,
	})
	if err != nil || bench.answer(step).Get("error") != "server_error" || bench.outcomes[0].Reason != signin.OtherIDM {
		t.Errorf("%+v, %v, recorded %+v", step, err, bench.outcomes)
	}
}

func TestAFreshSignInIsAskedForAndChecked(t *testing.T) {
	bench := newBench(t)
	wanted := request()
	wanted.Again, wanted.MaxAge = true, 300
	state := bench.begin(wanted)
	if !bench.asked.Again || bench.asked.MaxAge != 5*time.Minute {
		t.Errorf("the IDM is asked for %+v", bench.asked)
	}
	// Whoever sits at the browser can take the wish for a new sign-in out of the address.
	bench.said.SignedIn = time.Now().Add(-time.Minute)
	step, err := bench.finish(state)
	if err != nil || bench.answer(step).Get("error") != "login_required" ||
		bench.outcomes[0].Reason != signin.SignInTime {
		t.Errorf("%+v, %v, recorded %+v", step, err, bench.outcomes)
	}
	bench.said.SignedIn = time.Now().Add(-10 * time.Second)
	if step, err = bench.finish(bench.begin(wanted)); err != nil || step.Failure != nil {
		t.Errorf("within the tolerance: %+v, %v", step, err)
	}
}
