// Tests of signatures against a K18 whose answers about its keys the tests decide.

package signatures_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/signatures"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/provenance"
)

const signedFor = "k03.policy"

// statement is what K03 has signed in these tests.
var statement = []byte(`{"set":"sales"}`)

// bench is a K18 that publishes what a test wants.
type bench struct {
	signatures.Signer

	t         *testing.T
	catalogue *problem.Catalogue
	// signature is the right one, by the keys in all.
	signature jsontext.Value
	all       []jose.PublicKey

	mu        sync.Mutex
	published []jose.PublicKey
	// failure is the reason of the answer instead of keys, and asked how often somebody wanted them.
	failure string
	asked   int
}

// newBench returns a K18 that publishes the keys of the signature.
func newBench(t *testing.T) *bench {
	t.Helper()
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	service := func(address string) *keys.Service {
		return keys.NewService(kernel.Client("k03", keys.Provider(address), nil), servicetest.Catalogue(t, "k03"))
	}
	vault := service(kernel.Vault.Address)
	signature, err := signatures.Signer{Keys: vault}.Sign(ctx, statement)
	if err != nil {
		t.Fatal(err)
	}
	set, err := vault.KeySet(ctx, signedFor)
	if err != nil {
		t.Fatal(err)
	}
	made := &bench{
		t: t, catalogue: servicetest.Catalogue(t, "k18"), signature: signature, all: set.All(), published: set.All(),
	}
	made.Keys = service(kernel.Serve("k18", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k18"),
		Provided: []server.Provided{{
			Contract: keys.Contract, Handlers: server.Handlers{"jwksForPurpose": made.publish},
		}},
	}))
	return made
}

// publish answers with the keys or the failure of the moment.
func (b *bench) publish(context.Context, *server.Request) (*server.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked++
	if b.failure != "" {
		return nil, b.catalogue.New(b.failure)
	}
	set, err := jose.NewKeySet(b.published...)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(set)
	return &server.Answer{Status: http.StatusOK, Raw: text, MediaType: "application/jwk-set+json"}, err
}

// becomes changes what K18 answers from now on.
func (b *bench) becomes(failure string, published []jose.PublicKey) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failure, b.published = failure, published
}

// expects checks how often K18 was asked so far.
func (b *bench) expects(asked int, when string) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.asked != asked {
		b.t.Errorf("%s: K18 was asked %d times instead of %d", when, b.asked, asked)
	}
}

func TestTheSignatureOfK03IsValidOnlyForItsStatement(t *testing.T) {
	k18, ctx := newBench(t), servicetest.Run(t)
	verify := k18.Check(ctx)
	for range 50 {
		if err := verify(statement, k18.signature); err != nil {
			t.Fatal(err)
		}
	}
	changed := jsontext.Value(strings.Replace(string(k18.signature), "signature", "signed", 1))
	for name, wrong := range map[string]error{
		"another statement": verify([]byte(`{"set":"desk"}`), k18.signature),
		"no signature":      verify(statement, nil),
		"another form":      verify(statement, changed),
	} {
		if !errors.Is(wrong, provenance.ErrSignature) {
			t.Errorf("%s: %v", name, wrong)
		}
	}
	k18.expects(1, "for all of them")
}

// Without an answer of K18 nobody knows whether a signature is valid, and nobody may call it wrong.
func TestAFailureOfK18SaysNothingAboutASignature(t *testing.T) {
	for _, reason := range []string{"halted.provider", "halted.halt", "internal.unexpected", "invalid.not_found"} {
		k18, ctx := newBench(t), servicetest.Run(t)
		k18.becomes(reason, nil)
		verify := k18.Check(ctx)
		for range 50 {
			if err := verify(statement, k18.signature); err == nil || errors.Is(err, provenance.ErrSignature) {
				t.Fatalf("%s: %v", reason, err)
			}
		}
		if err := verify(statement, nil); !errors.Is(err, provenance.ErrSignature) {
			t.Errorf("%s: without a signature: %v", reason, err)
		}
		k18.expects(1, reason)
	}
}

// A key that K18 does not publish any more does not count. It is locked after a halt.
func TestAKeyThatK18DoesNotPublishDoesNotCount(t *testing.T) {
	for name, isGone := range map[string]func(key jose.PublicKey) bool{
		"no key at all":   func(jose.PublicKey) bool { return true },
		"one of two keys": func(key jose.PublicKey) bool { return key.Algorithm.IsPostQuantum() },
	} {
		k18, ctx := newBench(t), servicetest.Run(t)
		k18.becomes("", slices.DeleteFunc(slices.Clone(k18.all), isGone))
		if err := k18.Check(ctx)(statement, k18.signature); !errors.Is(err, provenance.ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
		k18.expects(1, name)
	}
}

// Right after an emergency rotation K03 signs with a key that another instance has not read yet.
func TestASignatureByANewKeyIsNotWrong(t *testing.T) {
	k18, ctx := newBench(t), servicetest.Run(t)
	k18.becomes("", nil)
	if err := k18.Check(ctx)(statement, k18.signature); !errors.Is(err, provenance.ErrSignature) {
		t.Fatalf("without the key: %v", err)
	}
	k18.becomes("", k18.all)
	verify := k18.Check(ctx)
	for range 50 {
		if err := verify(statement, k18.signature); err != nil {
			t.Fatalf("with the new key: %v", err)
		}
	}
	k18.expects(2, "the keys were read again")
}

// When K18 does not answer in that moment, nobody knows whether the key is a new one.
func TestAnUnknownKeyIsNotWrongWhileK18IsSilent(t *testing.T) {
	k18, ctx := newBench(t), servicetest.Run(t)
	k18.becomes("", nil)
	if _, err := k18.Keys.KeySet(ctx, signedFor); err != nil {
		t.Fatal(err)
	}
	k18.becomes("halted.provider", nil)
	verify := k18.Check(ctx)
	for range 50 {
		if err := verify(statement, k18.signature); err == nil || errors.Is(err, provenance.ErrSignature) {
			t.Fatalf("while K18 is silent: %v", err)
		}
	}
	k18.expects(2, "once more for all of them")
}
