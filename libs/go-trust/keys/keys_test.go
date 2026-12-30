// Tests of signatures and data keys against a stand-in for K18 with real keys.

package keys_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const holder = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")

// service returns the key service of a component at an address.
func service(t *testing.T, kernel *trusttest.Kernel, component, address string) *keys.Service {
	t.Helper()
	return keys.NewService(kernel.Client(component, keys.Provider(address), nil), servicetest.Catalogue(t, component))
}

// code returns the code of a problem.
func code(t *testing.T, err error) string {
	t.Helper()
	found, isProblem := problem.As(err)
	if !isProblem {
		t.Fatalf("not a problem: %v", err)
	}
	return found.Code
}

func TestTokenSignedByTheKeyServiceVerifies(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k19", kernel.Vault.Address)
	text, err := jose.SignCompact(ctx, own.Signer("k19.action-token"), jose.Header{Type: "at"}, []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	set, err := own.KeySet(ctx, "k19.action-token")
	if err != nil {
		t.Fatal(err)
	}
	message, err := jose.VerifyCompact(text, jose.Expectation{
		Type: "at", Algorithms: []jose.Algorithm{jose.MLDSA65}, Key: jose.KeysOf(set, "k19.action-token"),
	})
	if err != nil || string(message.Payload) != "payload" {
		t.Errorf("payload %q, %v", message.Payload, err)
	}
}

func TestDualSignaturesVerify(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	for component, purpose := range map[string]string{"k14": "k14.release", "k11": "k11.receipt"} {
		own := service(t, kernel, component, kernel.Vault.Address)
		signed, err := jose.SignSet(ctx, own.DualSigner(purpose), []byte(`{"halt":"1"}`))
		if err != nil {
			t.Fatalf("%s: %v", purpose, err)
		}
		set, err := own.KeySet(ctx, purpose)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := signed.Verify(nil, jose.KeysOf(set, purpose)); err != nil || len(signed.Signatures) != 2 {
			t.Errorf("%s: %d signatures, %v", purpose, len(signed.Signatures), err)
		}
	}
}

func TestASystemOutsideGetsASignatureItCanVerify(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	const purpose = "k02.external-token"
	own := service(t, kernel, "k02", kernel.Vault.Address)
	if err := own.CreateKey(ctx, purpose); err != nil {
		t.Fatal(err)
	}
	text, err := jose.SignCompact(ctx, own.ExternalSigner(purpose), jose.Header{Type: "JWT"}, []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	set, err := own.KeySet(ctx, purpose)
	if err != nil {
		t.Fatal(err)
	}
	message, err := jose.VerifyCompact(text, jose.Expectation{
		Type: "JWT", Algorithms: []jose.Algorithm{jose.ES256}, Key: jose.KeysOf(set, purpose),
	})
	if err != nil || string(message.Payload) != "payload" {
		t.Errorf("payload %q, %v", message.Payload, err)
	}
	_, err = jose.SignCompact(ctx, own.ExternalSigner("k02.access-token"), jose.Header{}, nil)
	if found := code(t, err); found != "k02.internal.bad_response" {
		t.Errorf("a purpose of the platform is signed with ES256: %s", found)
	}
}

func TestOnlyAStatementIsSignedWithEd25519(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k14", kernel.Vault.Address)
	_, err := jose.SignSet(ctx, own.DualSigner("k14.release"), bytes.Repeat([]byte("x"), 5000))
	if found := code(t, err); found != "k14.internal.unexpected" {
		t.Errorf("code %s", found)
	}
	if kernel.Vault.Used("sign k14.release") != 0 {
		t.Error("the content went to the key service")
	}
}

func TestWithoutTheKeyServiceTheComponentHalts(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k02", kernel.Vault.Address)
	kernel.Vault.Fail("halted.provider")
	_, errSign := jose.SignCompact(ctx, own.Signer("k02.access-token"), jose.Header{}, nil)
	_, errWrap := own.NewDataKey(ctx, "k02.data", "", "")
	for _, err := range []error{errSign, errWrap} {
		if found := code(t, err); found != "k02.halted.keys" {
			t.Errorf("code %s", found)
		}
	}
}

func TestWrongSignatureIsNotPassedOn(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	signer, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	public := signer.Public()
	public.KeyID = "k19.action-token/main@1"
	set, err := json.Marshal(map[string]any{"keys": []jose.PublicKey{public}})
	if err != nil {
		t.Fatal(err)
	}
	address := kernel.Serve("k18", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k18"), Verifier: kernel.Issuer.Verifier("k18"),
		Provided: []server.Provided{{Contract: keys.Contract, Handlers: server.Handlers{
			"jwksForPurpose": func(context.Context, *server.Request) (*server.Answer, error) {
				return &server.Answer{Status: http.StatusOK, Raw: set, MediaType: "application/jwk-set+json"}, nil
			},
			"sign": func(context.Context, *server.Request) (*server.Answer, error) {
				return server.JSON(http.StatusOK, map[string]any{
					"key": public.KeyID, "algorithm": public.Algorithm, "signature": "AAAA",
					"journal": map[string]any{"instance": "test", "sequence": 1, "hash": wire.SHA256(nil)},
				}), nil
			},
		}}},
	})
	own := service(t, kernel, "k19", address)
	_, err = jose.SignCompact(ctx, own.Signer("k19.action-token"), jose.Header{}, nil)
	if found := code(t, err); found != "k19.internal.bad_response" || !errors.Is(err, jose.ErrSignature) {
		t.Errorf("%s: %v", found, err)
	}
}

func TestSealedDataBelongsToItsPlace(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	box := service(t, kernel, "k02", kernel.Vault.Address).Box("k02.data")
	sealed, err := box.Seal(ctx, []byte("Any Name"), "person/1/name")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Data, []byte("Any Name")) {
		t.Error("the value is readable")
	}
	// Another instance has nothing in memory and asks the key service.
	other := service(t, kernel, "k02", kernel.Vault.Address).Box("k02.data")
	for range 2 {
		if value, err := other.Open(ctx, sealed, "person/1/name"); err != nil || string(value) != "Any Name" {
			t.Fatalf("value %q, %v", value, err)
		}
	}
	if used := kernel.Vault.Used("unwrap k02.data"); used != 1 {
		t.Errorf("the data key was unwrapped %d times", used)
	}
	if _, err := other.Open(ctx, sealed, "person/2/name"); !errors.Is(err, keys.ErrSealed) {
		t.Errorf("a moved value gives %v", err)
	}
	sealed.Data[len(sealed.Data)-1] ^= 1
	if _, err := other.Open(ctx, sealed, "person/1/name"); !errors.Is(err, keys.ErrSealed) {
		t.Errorf("a changed value gives %v", err)
	}
	if _, err := box.Seal(ctx, nil, "person/3/name"); err != nil || kernel.Vault.Used("wrap k02.data") != 1 {
		t.Errorf("a second value needed a new data key: %v", err)
	}
}

func TestAnIndexFindsATextWithoutShowingIt(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k02", kernel.Vault.Address)
	first, err := own.NewDataKey(ctx, "k02.data", "", "index")
	if err != nil {
		t.Fatal(err)
	}
	again, err := own.OpenDataKey(ctx, first.Key, first.Wrapped, "index")
	if err != nil {
		t.Fatal(err)
	}
	other, err := own.NewDataKey(ctx, "k02.data", "", "index")
	if err != nil {
		t.Fatal(err)
	}
	index := func(key *keys.DataKey, text, place string) string {
		made, err := key.Index(text, place)
		if err != nil {
			t.Fatal(err)
		}
		return string(made)
	}
	want := index(first, "ada", "user")
	if len(want) != 32 || index(again, "ada", "user") != want {
		t.Error("the same text is not found again")
	}
	for _, different := range []string{
		index(first, "eve", "user"), index(first, "ada", "mail"), index(other, "ada", "user"),
	} {
		if different == want {
			t.Error("another text, place or key gives the same index")
		}
	}
}

func TestDataKeyOfARing(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "standard"}
	if ring.ID() != "k13.person/"+string(holder)+"/2026/standard" {
		t.Errorf("ring %s", ring.ID())
	}
	if _, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1"); err == nil {
		t.Error("a ring that does not exist gives a key")
	}
	for range 2 {
		if err := own.CreateRing(ctx, ring); err != nil {
			t.Fatal(err)
		}
	}
	key, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := key.Seal([]byte("part"), "1/name")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.OpenDataKey(ctx, key.Key, key.Wrapped, "2"); err == nil {
		t.Error("the data key opens for another binding")
	}
	opened, err := own.OpenDataKey(ctx, key.Key, key.Wrapped, "1")
	if err != nil {
		t.Fatal(err)
	}
	if part, err := opened.Open(sealed, "1/name"); err != nil || string(part) != "part" {
		t.Errorf("part %q, %v", part, err)
	}
	opened.Expire()
	_, errOpen := opened.Open(sealed, "1/name")
	_, errSeal := opened.Seal(nil, "")
	if !errors.Is(errOpen, keys.ErrExpired) || !errors.Is(errSeal, keys.ErrExpired) {
		t.Errorf("an old data key gives %v and %v", errOpen, errSeal)
	}
}

func TestTheTokenOfThePersonIsOnlyForTheirOwnRings(t *testing.T) {
	kernel := trusttest.New(t)
	call := callctx.NewCall("personal-memory")
	call.Token = &callctx.Token{Subject: holder}
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	// Without a source of tokens a call for a person cannot be made at all.
	own := service(t, kernel, "k12", kernel.Vault.Address)
	if _, err := own.NewDataKey(ctx, "k12.data", "", ""); err != nil {
		t.Errorf("a key of the component needs a token: %v", err)
	}
	if err := own.CreateRing(ctx, keys.Ring{Purpose: "k12.user", Holder: holder}); err == nil {
		t.Error("the ring of a person was created without a token")
	}
}

func TestAKeyOnRequestIsCreatedOnce(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	early := service(t, kernel, "k02", kernel.Vault.Address)
	_, err := early.KeySet(ctx, "k02.external-token")
	if received, answered := client.Received(err); !answered || !received.HasReason("invalid.not_found") {
		t.Errorf("the key is there before anybody has asked for it: %v", err)
	}
	own := service(t, kernel, "k02", kernel.Vault.Address)
	for range 2 {
		if err := own.CreateKey(ctx, "k02.external-token"); err != nil {
			t.Fatal(err)
		}
	}
	if set, err := own.KeySet(ctx, "k02.external-token"); err != nil || set.Len() != 1 {
		t.Errorf("the key set has %d keys, %v", set.Len(), err)
	}
}

func TestKeySetsAreReadAgainAndGetTooOld(t *testing.T) {
	now, reads, failure := time.Now(), 0, error(nil)
	cache := keys.NewCacheAt(func() time.Time { return now }, func(context.Context) (jose.KeySet, error) {
		reads++
		return jose.KeySet{}, failure
	})
	for _, step := range []struct {
		name    string
		after   time.Duration
		failure error
		reads   int
		valid   bool
	}{
		{"first use", 0, nil, 1, true},
		{"within a minute", 50 * time.Second, nil, 1, true},
		{"after a minute", 20 * time.Second, nil, 2, true},
		{"not reachable", 2 * time.Minute, errors.New("no answer"), 3, true},
		{"asked again too early", time.Second, errors.New("no answer"), 3, true},
		{"too old", 3 * time.Minute, errors.New("no answer"), 4, false},
		{"reachable again", 3 * time.Second, nil, 5, true},
	} {
		now, failure = now.Add(step.after), step.failure
		_, err := cache.KeySet(t.Context())
		if reads != step.reads || (err == nil) != step.valid {
			t.Errorf("%s: %d reads, %v", step.name, reads, err)
		}
	}
}
