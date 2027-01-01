// Tests of getting and verifying tokens against a stand-in for K02 that issues real ones.

package tokens_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	person = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	target = "https://k09.test/v1/retrievals"
)

// calls returns the client with which a component calls K02.
func calls(t *testing.T, kernel *trusttest.Kernel, component string) *client.Client {
	t.Helper()
	return kernel.Client(component, tokens.Provider(kernel.Issuer.Address), nil)
}

// source returns the source of tokens of a component.
func source(t *testing.T, kernel *trusttest.Kernel, component string) *tokens.Source {
	t.Helper()
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	return tokens.NewSource(
		calls(t, kernel, component), kernel.Issuer.Address, servicetest.Catalogue(t, component), key)
}

// receive returns the call a component gets when a session calls it, with the verified token.
func receive(t *testing.T, kernel *trusttest.Kernel, component string, session *trusttest.Session) callctx.Call {
	t.Helper()
	call := callctx.NewCall("answer-question")
	call.Caller = "k05"
	text, key, err := session.Token(t.Context(), call, component)
	if err != nil {
		t.Fatal(err)
	}
	call.Token, err = kernel.Issuer.Verifier(component).Verify(request(t, text, key))
	if err != nil {
		t.Fatal(err)
	}
	return call
}

// request returns a request with a token and its proof.
func request(t *testing.T, token string, key *jose.LocalSigner) *http.Request {
	t.Helper()
	made := httptest.NewRequest(http.MethodPost, target, nil)
	if err := callctx.Authorize(t.Context(), made, token, key); err != nil {
		t.Fatal(err)
	}
	return made
}

func TestThePersonStaysTheSubjectOfTheNextToken(t *testing.T) {
	kernel := trusttest.New(t)
	call := receive(t, kernel, "k09", kernel.Issuer.Session(callctx.Token{Subject: person, Area: "sales"}))
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	own := source(t, kernel, "k09")
	text, key, err := own.Token(ctx, call, "k03")
	if err != nil {
		t.Fatal(err)
	}
	next, err := kernel.Issuer.Verifier("k03").Verify(request(t, text, key))
	if err != nil {
		t.Fatal(err)
	}
	if next.Subject != person || next.Area != "sales" || next.Client != "s-k09" || next.Acting() != "" {
		t.Errorf("next token %+v", next)
	}
	if again, _, err := own.Token(ctx, call, "k03"); err != nil || again != text {
		t.Errorf("the token was not used again: %v", err)
	}
	if _, _, err := own.Token(ctx, call, "k13"); err != nil || len(kernel.Issuer.Issued()) != 2 {
		t.Errorf("%d tokens for two components, %v", len(kernel.Issuer.Issued()), err)
	}
}

// A token for a step of a task plan lives shorter than that of a person; a longer one is refused.
func TestAnAgentHasATokenForItsStep(t *testing.T) {
	const agent = wire.Pseudonym("a-01h2xcejqtf2nbrexx3vqjhp44")
	kernel := trusttest.New(t)
	call := receive(t, kernel, "k11", kernel.Issuer.Session(callctx.Token{
		Subject: person, Actor: &callctx.Actor{Subject: agent}, Delegation: wire.NewID(), Autonomy: "supervised",
		Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}))
	if found, _ := call.Token.Agent(); found != agent || call.Token.Step == nil {
		t.Errorf("token %+v", call.Token)
	}
}

func TestAComponentGetsATokenOfItsOwn(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	call, _ := callctx.From(ctx)
	own := source(t, kernel, "k09")
	for _, area := range []wire.Area{"", "sales", "works", "sales", ""} {
		call.Area = area
		if _, _, err := own.Token(ctx, call, "k03"); err != nil {
			t.Fatal(err)
		}
	}
	// Each area has a token of its own, which is used again.
	var areas []wire.Area
	for _, issued := range kernel.Issuer.Issued() {
		if areas = append(areas, issued.Area); issued.Subject != "s-k09" {
			t.Errorf("issued %+v", issued)
		}
	}
	if !slices.Equal(areas, []wire.Area{"", "sales", "works"}) {
		t.Errorf("tokens for the areas %q", areas)
	}
}

func TestRefusalAndHaltOfTheTokenEndpointDiffer(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	call, _ := callctx.From(ctx)
	for failure, expected := range map[string][2]string{
		"invalid_grant":           {"k09.forbidden.denied", "k02.forbidden.denied"},
		"temporarily_unavailable": {"k09.halted.provider", "k02.halted.evidence"},
	} {
		kernel.Issuer.Fail(failure)
		_, _, err := source(t, kernel, "k09").Token(ctx, call, "k03")
		found, isProblem := problem.As(err)
		if !isProblem || found.Code != expected[0] || found.First().Code != expected[1] {
			t.Errorf("%s gives %v from %v", failure, err, found)
		}
	}
}

func TestWhoeverAsksK02DirectlyLearnsItsReason(t *testing.T) {
	kernel := trusttest.New(t)
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := tokens.Endpoint{Calls: calls(t, kernel, "k01"), Address: kernel.Issuer.Address}
	err = endpoint.Ask(servicetest.Run(t), key, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"s-k01"}, "code": {"nobody has got it"},
		"redirect_uri": {"https://mycelvion.example.org/signed-in"}, "code_verifier": {strings.Repeat("v", 43)},
	}, nil)
	if reason := tokens.Refusal(err); reason != "invalid_grant" {
		t.Errorf("the reason is %q, %v", reason, err)
	}
	if reason := tokens.Refusal(errors.New("no answer")); reason != "" {
		t.Errorf("another error has the reason %q", reason)
	}
}

// revocations returns the cut-off list of a component.
func revocations(t *testing.T, kernel *trusttest.Kernel) *tokens.Revocations {
	t.Helper()
	return tokens.NewRevocations(calls(t, kernel, "k09"), slog.New(slog.DiscardHandler))
}

func TestARevokedTokenIsRefused(t *testing.T) {
	kernel := trusttest.New(t)
	list := revocations(t, kernel)
	verifier := &callctx.Verifier{
		Issuer: kernel.Issuer.Address, Audience: "k09", Cutoffs: list,
		Keys: tokens.Keys(calls(t, kernel, "k09")).Check,
	}
	session := kernel.Issuer.Session(callctx.Token{Subject: person})
	verify := func() error {
		text, key, err := session.Token(t.Context(), callctx.Call{Caller: "k05"}, "k09")
		if err != nil {
			t.Fatal(err)
		}
		_, err = verifier.Verify(request(t, text, key))
		return err
	}
	if err := verify(); !errors.Is(err, callctx.ErrUnverifiable) {
		t.Errorf("without a list a token gives %v", err)
	}
	if err := list.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := verify(); err != nil {
		t.Errorf("valid token: %v", err)
	}
	kernel.Issuer.Revoke("principal", string(person))
	if err := list.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := verify(); !errors.Is(err, callctx.ErrToken) {
		t.Errorf("a revoked token gives %v", err)
	}
}

func TestAnOldListDecidesNothing(t *testing.T) {
	kernel, now := trusttest.New(t), time.Now()
	list := revocations(t, kernel)
	list.SetClock(func() time.Time { return now })
	if err := list.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(59 * time.Second)
	if err := list.Current(); err != nil {
		t.Errorf("list of 59 seconds: %v", err)
	}
	now = now.Add(time.Second)
	if _, err := list.RevokedBefore(t.Context(), "area", "sales"); err == nil || list.Current() == nil {
		t.Error("a list of one minute still decides")
	}
}

func TestAComponentWithoutAListAsksSoonAgain(t *testing.T) {
	kernel := trusttest.New(t)
	var asked atomic.Int32
	address := kernel.Listen("k02", true, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"until": %q, "entries": []}`, wire.Now())
	}))
	list := tokens.NewRevocations(
		kernel.Client("k09", tokens.Provider(address), nil), slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- list.Run(ctx) }()
	// With the pause of a component that has a list this would take ten seconds.
	for end := time.Now().Add(8 * time.Second); list.Current() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no list after %d questions", asked.Load())
		}
	}
	stop()
	now := time.Now()
	if err := <-ended; err != nil {
		t.Errorf("ordered end gives %v", err)
	}
	list.SetClock(func() time.Time { return now })
	if pause := list.Pause(); pause != 10*time.Second {
		t.Errorf("a component with a list waits %s", pause)
	}
	now = now.Add(time.Minute)
	if pause := list.Pause(); pause != 2*time.Second {
		t.Errorf("a component with an old list waits %s", pause)
	}
}

func TestRunReadsTheListAtOnceAndEndsWithItsContext(t *testing.T) {
	kernel := trusttest.New(t)
	list := revocations(t, kernel)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- list.Run(ctx) }()
	for end := time.Now().Add(20 * time.Second); list.Current() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the list is never read")
		}
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("ordered end gives %v", err)
	}
}
