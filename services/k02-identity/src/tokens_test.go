// Tests of the token service as the other components use it: over the network, with their certificates
// and with the parts every component has for tokens (K02 LLD 4 and 5.4).

package main

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// source returns what a component gets its tokens with.
func (s *stage) source(workload string) *tokens.Source {
	s.t.Helper()
	calls := s.Client(workload, tokens.Provider(s.unit.Address()), nil)
	number, _, _ := strings.Cut(workload, "-")
	return tokens.NewSource(calls, s.unit.Address(), servicetest.Catalogue(s.t, number), s.key())
}

// key returns a new key that a token can be bound to.
func (s *stage) key() *jose.LocalSigner {
	s.t.Helper()
	made, err := jose.GenerateLocalSigner()
	if err != nil {
		s.t.Fatal(err)
	}
	return made
}

// verifier checks tokens with what K02 publishes for everybody.
func (s *stage) verifier(component string) *callctx.Verifier {
	s.t.Helper()
	calls := s.Client(component, tokens.Provider(s.unit.Address()), nil)
	revocations := tokens.NewRevocations(calls, slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = revocations.Run(ctx)
	}()
	s.t.Cleanup(func() {
		stop()
		<-ended
	})
	s.wait("the list of what was cut off", func() bool { return revocations.Current() == nil })
	return &callctx.Verifier{
		Issuer: s.address, Audience: component, Cutoffs: revocations, Keys: tokens.Keys(calls).Check,
	}
}

// accept returns a token as its audience sees it in a call.
func (s *stage) accept(audience, text string, key *jose.LocalSigner) *callctx.Token {
	s.t.Helper()
	request := httptest.NewRequest(http.MethodPost, "https://"+audience+".test/v1/work", nil)
	if err := callctx.Authorize(s.t.Context(), request, text, key); err != nil {
		s.t.Fatal(err)
	}
	token, err := s.verifier(audience).Verify(request)
	if err != nil {
		s.t.Fatal(err)
	}
	return token
}

// called returns the call that a component gets from somebody who has just signed in. The test makes
// the token itself, with the key of K02, because these tests have no IDM.
func (s *stage) called(person wire.Pseudonym, component string) callctx.Call {
	s.t.Helper()
	ctx, now := servicetest.Run(s.t), time.Now().Unix()
	payload, err := json.Marshal(callctx.Token{
		Issuer: s.address, Subject: person, Audience: component, Scope: "read:knowledge read:model",
		Area: "works", Confirmation: callctx.Confirmation{Thumbprint: s.key().Public().Thumbprint()},
		Client: "s-k01", AuthTime: now, IssuedAt: now, Expires: now + 300, ID: wire.NewID(),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	text, err := jose.SignCompact(ctx, s.keys.Signer(tokenPurpose), jose.Header{Type: "at+jwt"}, payload)
	if err != nil {
		s.t.Fatal(err)
	}
	call, _ := callctx.From(ctx)
	if call.Token, err = s.verifier(component).VerifyText(ctx, text); err != nil {
		s.t.Fatal(err)
	}
	return call
}

// exchanges returns what the evidence chain says about requests for tokens, in their order: whom each
// is about, grant, audience, result and reason.
func (s *stage) exchanges() []string {
	s.t.Helper()
	var list []string
	for _, entry := range s.Chain.Entries("k02.token.exchange") {
		var fields map[string]string
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		if issued := fields["result"] == "issued"; issued != (fields["jti"] != "" && fields["expires"] != "") {
			s.t.Errorf("entry %v", fields)
		}
		list = append(list, strings.TrimSpace(strings.Join([]string{
			string(entry.Principal), fields["grant"], fields["audience"], fields["result"], fields["reason"],
		}, " ")))
	}
	return list
}

// A component that has read the keys before takes a token by the new key at once (K18 LLD 4.7).
func TestATokenCountsAtOnceAfterAnEmergencyRotation(t *testing.T) {
	stage := start(t)
	ctx, verifier := servicetest.Run(t), stage.verifier("k10")
	call, _ := callctx.From(ctx)
	for _, rotated := range []bool{false, true} {
		if rotated {
			stage.Vault.Lock(tokenPurpose, "halted.halt")
			stage.Vault.Renew(tokenPurpose)
		}
		text, _, err := stage.source("k09-sharepoint").Token(ctx, call, "k10")
		if err != nil {
			t.Fatalf("rotated %t: %v", rotated, err)
		}
		if _, err := verifier.VerifyText(ctx, text); err != nil {
			t.Errorf("rotated %t: %v", rotated, err)
		}
	}
}

func TestAComponentWorksOnItsOwnAccount(t *testing.T) {
	stage := start(t)
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	text, key, err := stage.source("k09-sharepoint").Token(ctx, call, "k10")
	if err != nil {
		t.Fatal(err)
	}
	token := stage.accept("k10", text, key)
	if token.Subject != "s-k09-sharepoint" || token.Area != "trade" || token.Scope != "read:knowledge write:knowledge" {
		t.Errorf("token %+v", token)
	}
	entry := stage.Chain.Only(t, "k02.token.exchange")
	if entry.Run != call.Run || stage.exchanges()[0] != "s-k09-sharepoint client_credentials k10 issued" {
		t.Errorf("recorded %v in run %s", stage.exchanges(), entry.Run)
	}
	found, code := stage.ask("k03", token.Subject, nil)
	if code != "" || found.Kind != "service" || found.State != "active" || len(found.Areas) != 2 {
		t.Errorf("K03 gets %+v, %s", found, code)
	}
	if _, code := stage.ask("k03", "s-k12", nil); code != "k02.invalid.not_found" {
		t.Errorf("a component that is not listed gives %q", code)
	}
}

func TestAPersonStaysTheSameFromComponentToComponent(t *testing.T) {
	stage := start(t)
	person := stage.observe(ada(true, "g-works")).Pseudonym
	call := stage.called(person, "k05")
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	source := stage.source("k05")
	text, key, err := source.Token(ctx, call, "k09")
	if err != nil {
		t.Fatal(err)
	}
	token := stage.accept("k09", text, key)
	if token.Subject != person || token.Client != "s-k05" || token.Area != "works" || token.Acting() != "" ||
		token.AuthTime != call.Token.AuthTime || token.Expires > call.Token.Expires {
		t.Errorf("token %+v", token)
	}
	calls := stage.Client("k05", tokens.Provider(stage.unit.Address()), source)
	plan := client.Input{Path: map[string]string{"plan": string(wire.NewID())}}
	_, err = calls.Call(ctx, "getTaskPlan", plan, nil)
	if received, answered := client.Received(err); !answered || received.Code != "k02.unavailable.not_built" {
		t.Errorf("K02 does not take its own token: %v", err)
	}
	if _, _, err := source.Token(ctx, call, "k13"); codeOf(err) != "k05.forbidden.denied" {
		t.Errorf("for a component that K05 does not call: %v", err)
	}
	stage.observe(ada(false))
	if _, _, err := source.Token(ctx, call, "k10"); codeOf(err) != "k05.forbidden.denied" {
		t.Errorf("after the end of access: %v", err)
	}
	want := []string{
		string(person) + " token_exchange k09 issued", string(person) + " token_exchange k02 issued",
		string(person) + " token_exchange k13 refused audience",
		string(person) + " token_exchange k10 refused revoked",
	}
	if found := stage.exchanges(); !slices.Equal(found, want) {
		t.Errorf("recorded %v", found)
	}
}

func TestNoTokenLeavesWithoutSignatureOrEvidence(t *testing.T) {
	stage := start(t)
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	for name, fail := range map[string]func(string){"K13": stage.Chain.Fail, "K18": stage.Vault.Fail} {
		source, before := stage.source("k09-sharepoint"), len(stage.exchanges())
		fail("halted.provider")
		if _, _, err := source.Token(ctx, call, "k10"); codeOf(err) != "k09.halted.provider" {
			t.Errorf("without %s: %v", name, err)
		}
		if found := stage.exchanges(); len(found) != before {
			t.Errorf("recorded without %s: %v", name, found)
		}
		fail("")
		// K02 pauses before it asks a K18 for its keys that has just not answered.
		stage.wait("a token with "+name+" again", func() bool {
			_, _, err := source.Token(ctx, call, "k10")
			return err == nil
		})
	}
}

// ownAccount is the form with which a component asks for a token of its own.
const ownAccount = "grant_type=client_credentials&audience=k10"

// refusal is an answer of the token endpoint that is no token.
type refusal struct {
	Status  int              `json:"-"`
	Name    string           `json:"error"`
	Problem *problem.Problem `json:"problem"`
}

// post sends a form to the token endpoint and returns its refusal.
func (s *stage) post(transport http.RoundTripper, form, proof string) refusal {
	s.t.Helper()
	address := s.unit.Address() + "/v1/token"
	request, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, address, strings.NewReader(form))
	if err != nil {
		s.t.Fatal(err)
	}
	if proof == "" {
		if err := callctx.Prove(s.t.Context(), request, s.key()); err != nil {
			s.t.Fatal(err)
		}
	} else {
		request.Header.Set(callctx.HeaderProof, proof)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := transport.RoundTrip(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer := refusal{Status: response.StatusCode}
	if err := json.UnmarshalRead(response.Body, &answer, json.RejectUnknownMembers(true)); err != nil {
		s.t.Fatalf("answer %+v, %v", answer, err)
	}
	return answer
}

// shows reports whether a refusal names the reason that everybody may know, and nothing beyond it: the entry
// in the evidence chain if K02 has decided, that the request is wrong otherwise, and nothing to a stranger.
func (r refusal) shows(decided, known bool) bool {
	switch {
	case !known:
		return r.Problem == nil
	case r.Problem == nil:
		return false
	case decided:
		return r.Problem.Code == "k02.forbidden.denied" && r.Problem.Evidence != nil && r.Problem.Detail == ""
	}
	return r.Problem.Class == problem.Invalid
}

func TestARefusalSaysNoMoreThanOAuthWants(t *testing.T) {
	stage := start(t)
	k12, stranger := stage.Identity("k12").Transport("k02"), stage.stranger("k02")
	defer k12.CloseIdleConnections()
	exchange := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {"k10"},
		"subject_token": {"x"}, "subject_token_type": {"urn:ietf:params:oauth:token-type:jwt"},
	}
	for _, each := range []struct {
		name      string
		transport http.RoundTripper
		form      string
		proof     string
		status    int
		failure   string
		reason    string
	}{
		{"no certificate", stranger, ownAccount, "", http.StatusUnauthorized, "invalid_client", ""},
		{"no certificate, unknown grant", stranger, "grant_type=password&audience=k10", "",
			http.StatusBadRequest, "invalid_request", ""},
		{"no certificate, no audience", stranger, "grant_type=client_credentials", "",
			http.StatusBadRequest, "invalid_request", ""},
		{"unknown grant", k12, "grant_type=password&audience=k10", "", http.StatusBadRequest, "invalid_request", ""},
		{"no audience", k12, "grant_type=client_credentials", "", http.StatusBadRequest, "invalid_request", ""},
		{"bad proof", k12, ownAccount, "a.b.c", http.StatusBadRequest, "invalid_dpop_proof",
			"client_credentials k10 refused proof"},
		{"not listed", k12, ownAccount, "", http.StatusBadRequest, "unauthorized_client",
			"client_credentials k10 refused not_listed"},
		{"token of the IDM", k12, exchange.Encode(), "", http.StatusBadRequest, "unsupported_grant_type",
			"token_exchange k10 refused not_built"},
	} {
		before := len(stage.exchanges())
		got := stage.post(each.transport, each.form, each.proof)
		if got.Status != each.status || got.Name != each.failure {
			t.Errorf("%s: %d %s", each.name, got.Status, got.Name)
		}
		if !got.shows(each.reason != "", each.transport != stranger) {
			t.Errorf("%s: %+v", each.name, got.Problem)
		}
		recorded := stage.exchanges()[before:]
		if each.reason == "" && len(recorded) != 0 ||
			each.reason != "" && !slices.Equal(recorded, []string{"s-k12 " + each.reason}) {
			t.Errorf("%s: recorded %v", each.name, recorded)
		}
	}
}

// Whoever asks for a token learns where a halt began, although the endpoint speaks the language of OAuth.
func TestAHaltOfTheTokenEndpointNamesItsOrigin(t *testing.T) {
	stage := start(t)
	k12 := stage.Identity("k12").Transport("k02")
	defer k12.CloseIdleConnections()
	stage.Chain.Fail("halted.provider")
	defer stage.Chain.Fail("")
	got := stage.post(k12, ownAccount, "")
	if got.Status != http.StatusServiceUnavailable || got.Name != "temporarily_unavailable" || got.Problem == nil {
		t.Fatalf("answer %+v", got)
	}
	if got.Problem.Class != problem.Halted || got.Problem.First().Code != "k13.halted.provider" {
		t.Errorf("the halt %+v began at %+v", got.Problem, got.Problem.First())
	}
}

func TestAProofIsGoodForOneToken(t *testing.T) {
	stage := start(t)
	transport := stage.Identity("k12").Transport("k02")
	defer transport.CloseIdleConnections()
	request := httptest.NewRequest(http.MethodPost, stage.unit.Address()+"/v1/token", nil)
	if err := callctx.Prove(t.Context(), request, stage.key()); err != nil {
		t.Fatal(err)
	}
	proof := request.Header.Get(callctx.HeaderProof)
	for _, want := range []string{"unauthorized_client", "invalid_dpop_proof"} {
		if got := stage.post(transport, ownAccount, proof); got.Name != want {
			t.Errorf("got %s, expected %s", got.Name, want)
		}
	}
}
