// Tests of the rules for tokens (K02 LLD 4 and 5.4): each rule has a case that breaks it.

package tokens_test

import (
	"context"
	"crypto/mldsa"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

const (
	address = "https://k02.test"
	person  = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent   = "a-01h2xcejqtf2nbrexx3vqjhp41"
)

// firstKey and nextKey are thumbprints of the keys a token is bound to, before and after an exchange.
var firstKey, nextKey = strings.Repeat("f", 43), strings.Repeat("n", 43)

// bench is an issuer with a directory of one person and an evidence chain in memory.
type bench struct {
	t         *testing.T
	signer    jose.Signer
	keys      jose.KeySet
	newer     jose.KeySet
	noKeys    error
	person    *directory.Person
	session   *tokens.Session
	cutoffs   map[string]time.Time
	audiences tokens.Audiences
	silent    error
	lost      error
	decisions []tokens.Decision
	sequence  uint64
}

func newBench(t *testing.T) *bench {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewLocalSigner("k02.access-token/main@1", private)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := jose.NewKeySet(signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	return &bench{t: t, signer: signer, keys: keys, newer: keys, person: &directory.Person{
		Pseudonym: person, State: directory.Active, Areas: []wire.Area{"trade", "works"},
	}, audiences: tokens.Audiences{
		"k01-web": {"k09"}, "k05-assistant": {"k09"}, "k09-sharepoint": {"k10"},
	}, session: &tokens.Session{
		ID: wire.NewID(), Person: person, Client: "s-k01-web",
		Scope:    tokens.NewScope("read:knowledge", "read:model"),
		SignedIn: time.Now().Add(-time.Minute), Ends: time.Now().Add(time.Hour),
		Idle: 10 * time.Minute,
	}}
}

// Get implements tokens.Directory.
func (b *bench) Get(_ context.Context, pseudonym wire.Pseudonym) (*directory.Person, error) {
	if b.person == nil || b.person.Pseudonym != pseudonym {
		return nil, nil
	}
	found := *b.person
	found.AsOf = time.Now()
	return &found, nil
}

// Now implements tokens.Directory.
func (b *bench) Now(context.Context) (time.Time, error) { return time.Now(), nil }

// Exchanged implements tokens.Records.
func (b *bench) Exchanged(_ context.Context, decision tokens.Decision) (wire.EvidenceRef, error) {
	if b.silent != nil {
		return wire.EvidenceRef{}, b.silent
	}
	b.sequence++
	b.decisions = append(b.decisions, decision)
	return wire.EvidenceRef{Sequence: b.sequence}, nil
}

// RevokedBefore implements callctx.Cutoffs.
func (b *bench) RevokedBefore(_ context.Context, kind, id string) (time.Time, error) {
	return b.cutoffs[kind+" "+id], nil
}

// issue asks for a token.
func (b *bench) issue(request tokens.Request) (*tokens.Issued, error) {
	b.t.Helper()
	services, err := tokens.NewServices(tokens.Service{
		Name: "k09-sharepoint", Areas: []wire.Area{"works", "trade"},
		Scope: tokens.NewScope("write:knowledge", "read:knowledge"),
	})
	if err != nil {
		b.t.Fatal(err)
	}
	return tokens.NewIssuer(tokens.Settings{
		Address: address, Services: services, Directory: b, Sessions: b, Records: b, Signer: b.signer, Cutoffs: b,
		Keys: b.check, Audiences: b.audiences,
	}).Issue(b.t.Context(), request)
}

// check runs a check with the keys, and once more with the newer ones when the key is unknown.
func (b *bench) check(ctx context.Context, check func(jose.KeySet) error) error {
	if err := b.keys.Check(ctx, check); !errors.Is(err, jose.ErrUnknownKey) {
		return err
	}
	if b.noKeys != nil {
		return fmt.Errorf("%w: %w", jose.ErrNoKeys, b.noKeys)
	}
	return b.newer.Check(ctx, check)
}

// given returns the claims of the token K05 was called with.
func given() callctx.Token {
	now := time.Now().Unix()
	return callctx.Token{
		Issuer: address, Subject: person, Audience: "k05", Scope: "read:knowledge write:knowledge", Area: "works",
		Confirmation: callctx.Confirmation{Thumbprint: firstKey}, Client: "s-k01",
		AuthTime: now - 600, IssuedAt: now - 60, Expires: now + 240, ID: wire.NewID(),
	}
}

// sign returns a token with claims.
func (b *bench) sign(claims callctx.Token, signer jose.Signer) string {
	b.t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		b.t.Fatal(err)
	}
	text, err := jose.SignCompact(b.t.Context(), signer, jose.Header{Type: "at+jwt"}, payload)
	if err != nil {
		b.t.Fatal(err)
	}
	return text
}

// read returns the claims of an issued token as its audience sees them.
func (b *bench) read(text, audience string) *callctx.Token {
	b.t.Helper()
	verifier := &callctx.Verifier{
		Issuer: address, Audience: audience, Cutoffs: b, Keys: b.keys.Check,
	}
	token, err := verifier.VerifyText(b.t.Context(), text)
	if err != nil {
		b.t.Fatal(err)
	}
	return token
}

// fromK05 is the request of K05 to go on to K09.
func (b *bench) fromK05(claims callctx.Token) tokens.Request {
	return tokens.Request{
		Grant: tokens.Exchange, Audience: "k09", Subject: b.sign(claims, b.signer),
		Holder: tokens.Holder{Name: "k05-assistant", Key: nextKey},
	}
}

func TestTheNextComponentGetsTheSamePerson(t *testing.T) {
	b := newBench(t)
	claims := given()
	request := b.fromK05(claims)
	issued, err := b.issue(request)
	if err != nil {
		t.Fatal(err)
	}
	token := b.read(issued.Text, "k09")
	if token.Subject != person || token.Area != "works" || token.AuthTime != claims.AuthTime || token.Actor != nil {
		t.Errorf("the person has become %+v", token)
	}
	if token.Client != "s-k05-assistant" || token.Confirmation.Thumbprint != request.Holder.Key {
		t.Errorf("held by %s with key %s", token.Client, token.Confirmation.Thumbprint)
	}
	if token.Scope != claims.Scope || token.Expires != claims.Expires || token.ID == claims.ID {
		t.Errorf("scope %q until %d", token.Scope, token.Expires)
	}
	if len(b.decisions) != 1 || b.decisions[0].Principal != person || b.decisions[0].Token.ID != token.ID {
		t.Errorf("recorded %+v", b.decisions)
	}
}

func TestAnExchangeCanGiveLess(t *testing.T) {
	b := newBench(t)
	request := b.fromK05(given())
	request.Scope = tokens.ParseScope("read:knowledge")
	issued, err := b.issue(request)
	if err != nil {
		t.Fatal(err)
	}
	if token := b.read(issued.Text, "k09"); issued.Scope != "read:knowledge" || token.Scope != issued.Scope {
		t.Errorf("scope %q in a token with %q", issued.Scope, token.Scope)
	}
}

func TestAnExchangeNeverGivesMore(t *testing.T) {
	stranger := newBench(t).signer
	for name, each := range map[string]struct {
		claims    func(*callctx.Token)
		world     func(*bench, *tokens.Request)
		answer    string
		reason    tokens.Reason
		principal wire.Pseudonym
	}{
		"token of another component": {claims: func(c *callctx.Token) { c.Audience = "k10" },
			answer: "invalid_grant", reason: tokens.BadSubject, principal: "s-k05-assistant"},
		"expired": {claims: func(c *callctx.Token) { c.IssuedAt -= 400; c.Expires -= 400 },
			answer: "invalid_grant", reason: tokens.BadSubject, principal: "s-k05-assistant"},
		"just expired": {claims: func(c *callctx.Token) { c.IssuedAt -= 241; c.Expires -= 241 },
			answer: "invalid_grant", reason: tokens.BadSubject, principal: person},
		"signed by a stranger": {world: func(b *bench, r *tokens.Request) { r.Subject = b.sign(given(), stranger) },
			answer: "invalid_grant", reason: tokens.BadSubject, principal: "s-k05-assistant"},
		"cut off": {world: func(b *bench, _ *tokens.Request) {
			b.cutoffs = map[string]time.Time{"principal " + person: time.Now().Add(-time.Minute)}
		}, answer: "invalid_grant", reason: tokens.Revoked, principal: person},
		"token of an agent": {claims: func(c *callctx.Token) {
			c.Actor, c.Delegation, c.Autonomy = &callctx.Actor{Subject: agent}, wire.NewID(), "assist"
			c.Step, c.Expires = &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1}, c.IssuedAt+90
		}, answer: "invalid_grant", reason: tokens.AgentSubject, principal: person},
		"suspended": {world: func(b *bench, _ *tokens.Request) { b.person.State = directory.Suspended },
			answer: "invalid_grant", reason: tokens.Inactive, principal: person},
		"unknown": {world: func(b *bench, _ *tokens.Request) { b.person = nil },
			answer: "invalid_grant", reason: tokens.Inactive, principal: person},
		"service that is not listed": {claims: func(c *callctx.Token) { c.Subject = "s-k12" },
			answer: "invalid_grant", reason: tokens.Inactive, principal: "s-k12"},
		"moved to another area": {world: func(b *bench, _ *tokens.Request) { b.person.Areas = []wire.Area{"trade"} },
			answer: "invalid_grant", reason: tokens.OtherArea, principal: person},
		"another area": {world: func(_ *bench, r *tokens.Request) { r.Area = "trade" },
			answer: "invalid_grant", reason: tokens.OtherArea, principal: person},
		"wider scope": {world: func(_ *bench, r *tokens.Request) {
			r.Scope = tokens.ParseScope("read:knowledge read:model")
		}, answer: "invalid_scope", reason: tokens.WiderScope, principal: person},
		"unknown grant": {world: func(_ *bench, r *tokens.Request) { r.Grant = "password" },
			answer: "unsupported_grant_type", reason: tokens.NotBuilt, principal: "s-k05-assistant"},
	} {
		t.Run(name, func(t *testing.T) {
			b, claims := newBench(t), given()
			if each.claims != nil {
				each.claims(&claims)
			}
			request := b.fromK05(claims)
			if each.world != nil {
				each.world(b, &request)
			}
			issued, err := b.issue(request)
			b.expectRefusal(issued, err, each.answer, each.reason, each.principal)
		})
	}
}

// expectRefusal checks a refusal and its record.
func (b *bench) expectRefusal(
	issued *tokens.Issued, err error, answer string, reason tokens.Reason, principal wire.Pseudonym,
) {
	b.t.Helper()
	var refusal *tokens.Refusal
	if issued != nil || !errors.As(err, &refusal) {
		b.t.Fatalf("got %+v, %v", issued, err)
	}
	if refusal.Answer != answer || refusal.Reason != reason || refusal.Evidence.Sequence != 1 {
		b.t.Errorf("answer %s, reason %s, entry %d", refusal.Answer, refusal.Reason, refusal.Evidence.Sequence)
	}
	if len(b.decisions) != 1 || b.decisions[0].Token != nil || b.decisions[0].Reason != reason ||
		b.decisions[0].Principal != principal {
		b.t.Errorf("recorded %+v", b.decisions)
	}
}
