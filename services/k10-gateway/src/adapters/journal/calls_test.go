// Tests of entries about calls to models, with the stand-ins of K02 and K13.

package journal

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp42"

// behind returns a context with a call that has the token of the person.
func behind(t *testing.T, kernel *trusttest.Kernel) context.Context {
	t.Helper()
	call := callctx.NewCall("operations")
	text, _, err := kernel.Issuer.Session(callctx.Token{Subject: person}).Token(t.Context(), call, "k10")
	if err != nil {
		t.Fatal(err)
	}
	if call.Token, err = kernel.Issuer.Verifier("k10").VerifyText(t.Context(), text); err != nil {
		t.Fatal(err)
	}
	ctx, end := callctx.With(t.Context(), call)
	t.Cleanup(end)
	return ctx
}

// connected returns the way of K10 to K13, with tokens of K02.
func connected(t *testing.T, kernel *trusttest.Kernel) Calls {
	t.Helper()
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	catalogue := servicetest.Catalogue(t, "k10")
	issuer := kernel.Client("k10", tokens.Provider(kernel.Issuer.Address), nil)
	source := tokens.NewSource(issuer, kernel.Issuer.Address, catalogue, key)
	chain := kernel.Client("k10", evidence.Provider(kernel.Chain.Address), source)
	return Calls{evidence.NewWriter("k10", chain, catalogue)}
}

// ending returns the end of a call with some result.
func ending(result calls.Result) []calls.Entry {
	hash := wire.SHA256(nil)
	return []calls.Entry{{
		Task: "embed", DataClass: "internal", Rules: "works@0", Result: result, Prompt: hash,
		RefersTo: wire.EvidenceRef{Sequence: 1, Hash: hash}.Form(),
	}}
}

// Only when the token is the reason does K10 write on its own account.
func TestATokenThatDoesNotCountIsKnown(t *testing.T) {
	kernel := trusttest.New(t)
	chain, ctx := connected(t, kernel), behind(t, kernel)
	for _, test := range []struct {
		name   string
		change func()
		token  bool
	}{
		{"K02 refuses", func() { kernel.Issuer.Fail("invalid_grant") }, true},
		{"K02 is away", func() { kernel.Issuer.Fail("temporarily_unavailable") }, true},
		{"K13 is away", func() {
			kernel.Issuer.Fail("")
			kernel.Chain.Fail("halted.log")
		}, false},
		{"K13 cannot check the token", func() { kernel.Chain.Fail("halted.provider") }, true},
		{"K13 refuses the token", func() {
			kernel.Chain.Fail("")
			kernel.Issuer.Revoke("principal", person)
		}, true},
	} {
		test.change()
		_, err := chain.End(ctx, ending("complete"), nil)
		if err == nil || errors.Is(err, calls.ErrToken) != test.token {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

func TestACallHasOneEnd(t *testing.T) {
	kernel := trusttest.New(t)
	chain, ctx := connected(t, kernel), behind(t, kernel)
	first, err := chain.End(ctx, ending("complete"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := chain.End(ctx, ending("complete"), nil); err != nil || !reflect.DeepEqual(again, first) {
		t.Errorf("the same end is %v, then %v, %v", first, again, err)
	}
	if other, err := chain.End(ctx, ending("stopped"), nil); err == nil || errors.Is(err, calls.ErrToken) {
		t.Errorf("another end: %v, %v", other, err)
	}
	kernel.Chain.Only(t, "f.model")
}
