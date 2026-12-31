// Tests of keys that change at once: an emergency rotation must cost nobody a good signature, K18 must be asked
// before a new key is refused, and invented keys must not become many questions.

package keys_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

const tokens = "k19.action-token"

// version returns the name of a version of the key of tokens.
func version(number int) string { return fmt.Sprintf("%s/post-quantum@%d", tokens, number) }

// publish returns a key set with some versions.
func publish(t *testing.T, versions ...int) jose.KeySet {
	t.Helper()
	signer, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	published := make([]jose.PublicKey, 0, len(versions))
	for _, number := range versions {
		key := signer.Public()
		key.KeyID = version(number)
		published = append(published, key)
	}
	set, err := jose.NewKeySet(published...)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// needs returns a check that needs a key.
func needs(keyID string) func(jose.KeySet) error {
	return func(set jose.KeySet) error {
		_, err := jose.KeysOf(set, tokens)(jose.Header{Algorithm: jose.MLDSA65, KeyID: keyID})
		return err
	}
}

func TestAnUnknownKeyIsLookedUpBeforeItIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before, after := publish(t, 1, 2), publish(t, 3)
		for name, test := range map[string]struct {
			key     string
			failure error
			reads   int
			// want is the error, apart from what it wraps.
			want error
		}{
			"known":                       {version(2), nil, 1, nil},
			"after an emergency rotation": {version(3), nil, 2, nil},
			"nobody has it":               {version(4), nil, 2, jose.ErrKey},
			"K18 does not answer":         {version(3), errSilent, 2, jose.ErrNoKeys},
			"locked long ago":             {version(0), nil, 1, jose.ErrKey},
			"of another purpose":          {"k11.receipt/post-quantum@3", nil, 1, jose.ErrKey},
			"known while K18 is silent":   {version(2), errSilent, 1, nil},
		} {
			vault := &source{set: before}
			cache := keys.NewCache(vault.read)
			if _, err := cache.KeySet(t.Context()); err != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Second)
			vault.set, vault.failure = after, test.failure
			err := cache.Check(t.Context(), needs(test.key))
			if !errors.Is(err, test.want) || vault.reads != test.reads {
				t.Errorf("%s: %d reads, %v", name, vault.reads, err)
			}
			if errors.Is(err, jose.ErrKey) && errors.Is(err, jose.ErrNoKeys) {
				t.Errorf("%s: a halt is a refusal: %v", name, err)
			}
		}
	})
}

// Somebody invents names of keys, 20 every 50 ms for ten seconds. K18 is asked ten times in a second, everybody gets
// an answer at once, and nobody with a good signature waits.
func TestInventedKeysDoNotBecomeManyQuestions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &source{set: publish(t, 1), takes: 20 * time.Millisecond}
		cache := keys.NewCache(vault.read)
		if _, err := cache.KeySet(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		var strangers sync.WaitGroup
		begun := time.Now()
		for attempt := range 200 {
			for each := range 20 {
				strangers.Go(func() {
					err := cache.Check(t.Context(), needs(version(1000+20*attempt+each)))
					if !errors.Is(err, jose.ErrUnknownKey) {
						t.Errorf("an invented key gives %v", err)
					}
				})
			}
			synctest.Wait()
			asked := time.Now()
			if err := cache.Check(t.Context(), needs(version(1))); err != nil || time.Since(asked) != 0 {
				t.Fatalf("a good signature waited %s, %v", time.Since(asked), err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		strangers.Wait()
		if took := time.Since(begun); took > 10*time.Second+200*time.Millisecond {
			t.Errorf("the last stranger was answered after %s", took)
		}
		// One look at the start, one when the strangers came, and ten for each second that follows.
		if vault.reads > 102 {
			t.Errorf("K18 was asked %d times", vault.reads)
		}
	})
}

// While K18 is silent, whoever asks for a new key gets a halt, and those whose key is known go on.
func TestASilentKeyServiceIsNotAskedForEveryInventedKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &source{set: publish(t, 1)}
		cache := keys.NewCache(vault.read)
		if _, err := cache.KeySet(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		vault.takes, vault.failure = 5*time.Second, errSilent
		var strangers sync.WaitGroup
		for each := range 50 {
			strangers.Go(func() {
				if err := cache.Check(t.Context(), needs(version(2+each))); !errors.Is(err, jose.ErrNoKeys) {
					t.Errorf("without an answer of K18 a new key gives %v", err)
				}
			})
		}
		synctest.Wait()
		if err := cache.Check(t.Context(), needs(version(1))); err != nil {
			t.Errorf("a known key gives %v", err)
		}
		strangers.Wait()
		if vault.reads != 2 {
			t.Errorf("K18 was asked %d times", vault.reads)
		}
	})
}

// A component signs on after an emergency rotation. While the key is halted K18 says so, and later that it is
// locked; both mean the same for a component that still names the old version.
func TestASignatureChangesToTheNewKey(t *testing.T) {
	for _, reason := range []string{"halted.halt", "forbidden.state"} {
		kernel, ctx := trusttest.New(t), servicetest.Run(t)
		own := service(t, kernel, "k13", kernel.Vault.Address)
		single, dual := own.Signer(tokens), own.DualSigner("k13.checkpoint")
		sign := func() (string, error) {
			text, err := jose.SignCompact(ctx, single, jose.Header{Type: "at"}, []byte("payload"))
			if err != nil {
				return "", err
			}
			_, err = jose.SignSet(ctx, dual, []byte("statement"))
			return text, err
		}
		if _, err := sign(); err != nil {
			t.Fatal(err)
		}
		for _, purpose := range []string{tokens, "k13.checkpoint"} {
			kernel.Vault.Lock(purpose, reason)
			kernel.Vault.Renew(purpose)
		}
		text, err := sign()
		if err != nil {
			t.Fatalf("%s: %v", reason, err)
		}
		message, err := own.Published(tokens).VerifyCompact(ctx, text, tokens, jose.Expectation{
			Type: "at", Algorithms: []jose.Algorithm{jose.MLDSA65},
		})
		if err != nil || message.Header.KeyID != version(2) {
			t.Errorf("%s: signed with %s, %v", reason, message.Header.KeyID, err)
		}
	}
}

// Without a new version there is nothing to sign with. That is a halt while the key is halted and also when the
// halt has ended before K18 could make the new version. K18 is asked for one signature only.
func TestAHaltedKeyWithoutASuccessorIsAHalt(t *testing.T) {
	for _, reason := range []string{"halted.halt", "forbidden.state"} {
		t.Run(reason, func(t *testing.T) { haltsWithoutASuccessor(t, reason) })
	}
}

// One key of a pair can be locked alone. The other one is active then, and the purpose still has no key that is
// asked for: a halt, and no mistake of the component.
func TestHalfAPairIsAHalt(t *testing.T) {
	const purpose = "k13.checkpoint"
	for _, half := range []string{"classical", "post-quantum"} {
		kernel, ctx := trusttest.New(t), servicetest.Run(t)
		own := service(t, kernel, "k13", kernel.Vault.Address)
		sign := func() error {
			_, err := jose.SignSet(ctx, own.DualSigner(purpose), []byte("statement"))
			return err
		}
		if err := sign(); err != nil {
			t.Fatal(err)
		}
		kernel.Vault.LockOnly(purpose, half, "halted.halt")
		for attempt := range 2 { // the second one begins with a key set that lacks the key
			if found := code(t, sign()); found != "k13.halted.keys" {
				t.Errorf("without its %s key, attempt %d: %s", half, attempt, found)
			}
		}
		kernel.Vault.Renew(purpose)
		if err := sign(); err != nil {
			t.Errorf("with a new %s key: %v", half, err)
		}
	}
}

func haltsWithoutASuccessor(t *testing.T, reason string) {
	t.Helper()
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k19", kernel.Vault.Address)
	sign := func() error {
		_, err := jose.SignCompact(ctx, own.Signer(tokens), jose.Header{Type: "at"}, []byte("payload"))
		return err
	}
	if err := sign(); err != nil {
		t.Fatal(err)
	}
	kernel.Vault.Lock(tokens, reason)
	for attempt := range 2 { // the second one begins with a key set that has no key
		if found := code(t, sign()); found != "k19.halted.keys" {
			t.Errorf("attempt %d: %s", attempt, found)
		}
	}
	if used := kernel.Vault.Used("sign " + tokens); used != 2 {
		t.Errorf("K18 was asked for %d signatures", used)
	}
	kernel.Vault.Renew(tokens)
	if err := sign(); err != nil {
		t.Errorf("with a new version: %v", err)
	}
}
