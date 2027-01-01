// Tests of what K18 says about locked keys and about signatures by them.

package keys_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

const signing = "k13.checkpoint"

// signed returns the two signatures of one call over a message.
func signed(ctx context.Context, t *testing.T, own *keys.Service, message string) []jose.Claim {
	t.Helper()
	signer := own.DualSigner(signing)
	classical, postQuantum, err := signer.SigningKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	one, other, err := signer.SignBoth(ctx, jose.DualRequest{
		Classical: classical, ClassicalInput: []byte(message),
		PostQuantum: postQuantum, PostQuantumInput: []byte(message),
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := own.KeySet(ctx, signing)
	if err != nil {
		t.Fatal(err)
	}
	claims := make([]jose.Claim, 2)
	for index, name := range []string{classical.KeyID, postQuantum.KeyID} {
		key, found := set.Find(name)
		if !found {
			t.Fatalf("no key %s", name)
		}
		claims[index] = jose.Claim{Key: key, Message: []byte(message), Signature: [][]byte{one, other}[index]}
	}
	return claims
}

func TestALockedKeyIsListedWithItsTime(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	past := own.Past(signing)
	if locked, err := past.LockedKeys(ctx); err != nil || len(locked) != 0 {
		t.Errorf("%+v, %v before any halt", locked, err)
	}
	claims := signed(ctx, t, own, "text")
	for _, test := range []struct {
		name, reason string
		count        int
		isTimed      bool
	}{{"classical", "halted.halt", 1, false}, {"post-quantum", "forbidden.state", 2, true}} {
		kernel.Vault.LockOnly(signing, test.name, test.reason)
		locked, err := past.LockedKeys(ctx)
		if err != nil || len(locked) != test.count {
			t.Fatalf("%+v, %v", locked, err)
		}
		last := locked[test.count-1]
		expected := claims[test.count-1].Key
		if last.Thumbprint() != expected.Thumbprint() || last.KeyID != expected.KeyID || last.Active ||
			last.At.IsZero() == test.isTimed {
			t.Errorf("%+v, expected %s", last, expected.KeyID)
		}
	}
}

func TestOnlyWhatOneCallHasSignedIsConfirmed(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	past := own.Past(signing)
	one, other := signed(ctx, t, own, "one"), signed(ctx, t, own, "other")
	kernel.Vault.Lock(signing, "forbidden.state")
	turned := slices.Clone(one)
	slices.Reverse(turned)
	for name, claims := range map[string][]jose.Claim{"as signed": one, "in another order": turned} {
		confirmed, err := past.Confirm(ctx, claims)
		if err != nil || confirmed.At.IsZero() || confirmed.Instance == "" || confirmed.Hash == "" {
			t.Errorf("%s: %+v, %v", name, confirmed, err)
		}
	}
	changed := slices.Clone(one)
	changed[1].Message = []byte("other")
	for name, claims := range map[string][]jose.Claim{
		"of two calls": {one[0], other[1]}, "only one of them": one[:1], "about another text": changed,
	} {
		if confirmed, err := past.Confirm(ctx, claims); !errors.Is(err, jose.ErrUnconfirmed) {
			t.Errorf("%s: %+v, %v", name, confirmed, err)
		}
	}
	kernel.Vault.ForgetSignatures()
	if confirmed, err := past.Confirm(ctx, one); !errors.Is(err, jose.ErrUnconfirmed) {
		t.Errorf("a journal without entries: %+v, %v", confirmed, err)
	}
}

func TestWithoutAnAnswerNothingIsUnconfirmed(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	claims := signed(ctx, t, own, "text")
	kernel.Vault.Fail("halted.provider")
	_, errLocked := own.Past(signing).LockedKeys(ctx)
	_, errConfirm := own.Past(signing).Confirm(ctx, claims)
	for _, err := range []error{errLocked, errConfirm} {
		if found := code(t, err); found != "k13.halted.keys" || errors.Is(err, jose.ErrUnconfirmed) {
			t.Errorf("code %s, %v", found, err)
		}
	}
}
