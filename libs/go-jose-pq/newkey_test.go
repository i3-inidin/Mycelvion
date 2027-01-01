// Tests of keys that change: one that a set does not have yet, one that counts no more, and one that is replaced
// while somebody signs.

package jose

import (
	"context"
	"errors"
	"testing"
)

const purpose = "k19.action-token"

func TestOnlyANewerKeyCanBeUnknown(t *testing.T) {
	set, err := NewKeySet(newSigner(t, purpose+"/post-quantum@3").Public(), newSigner(t, "thumbprint").Public())
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		key     string
		unknown bool
	}{
		"the next version":              {purpose + "/post-quantum@4", true},
		"a much later version":          {purpose + "/post-quantum@4294967295", true},
		"another key of the purpose":    {purpose + "/classical@1", true},
		"a version that counts no more": {purpose + "/post-quantum@2", false},
		"a key of another purpose":      {"k11.receipt/post-quantum@4", false},
		"no version":                    {purpose + "/post-quantum", false},
		"a version that is no number":   {purpose + "/post-quantum@x", false},
		"a version in another form":     {purpose + "/post-quantum@04", false},
		"a version that is too large":   {purpose + "/post-quantum@4294967296", false},
		"no key":                        {"", false},
	} {
		_, err := KeysOf(set, purpose)(Header{Algorithm: MLDSA65, KeyID: test.key})
		if !errors.Is(err, ErrKey) || errors.Is(err, ErrUnknownKey) != test.unknown {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheReasonOfAnUnknownKeyReachesTheVerifier(t *testing.T) {
	old, next := newSigner(t, purpose+"/post-quantum@1"), newSigner(t, purpose+"/post-quantum@2")
	token, err := SignCompact(t.Context(), next, Header{Type: "at+jwt"}, []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	expected := expect(t, "at+jwt", old)
	if _, err := VerifyCompact(token, expected); !errors.Is(err, ErrUnknownKey) || !errors.Is(err, ErrRefused) {
		t.Errorf("a token by a new key gives %v", err)
	}
	signer := newDualSigner(t, purpose)
	signed, err := SignSet(t.Context(), signer, []byte("receipt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signed.Verify(nil, expected.Key); !errors.Is(err, ErrUnknownKey) || !errors.Is(err, ErrRefused) {
		t.Errorf("a signature set by a new key gives %v", err)
	}
}

// changing is a signer whose key is replaced as often as it says, always just before it signs.
type changing struct {
	*dualSigner

	left, tried int
}

// Sign implements Signer.
func (c *changing) Sign(ctx context.Context, key KeyInfo, message []byte) ([]byte, error) {
	if c.tried++; c.left > 0 {
		c.left--
		return nil, ErrKeyReplaced
	}
	return c.postQuantum.Sign(ctx, key, message)
}

// SigningKey implements Signer.
func (c *changing) SigningKey(ctx context.Context) (KeyInfo, error) {
	return c.postQuantum.SigningKey(ctx)
}

// SignBoth implements DualSigner.
func (c *changing) SignBoth(ctx context.Context, request DualRequest) ([]byte, []byte, error) {
	if _, err := c.Sign(ctx, request.PostQuantum, request.PostQuantumInput); err != nil {
		return nil, nil, err
	}
	return c.dualSigner.SignBoth(ctx, request)
}

func TestAReplacedKeyIsChangedOnce(t *testing.T) {
	for times, valid := range []bool{true, true, false} {
		compact := &changing{dualSigner: newDualSigner(t, purpose), left: times}
		_, err := SignCompact(t.Context(), compact, Header{Type: "at+jwt"}, []byte("payload"))
		if (err == nil) != valid || compact.tried != min(times+1, 2) {
			t.Errorf("a token, replaced %d times: tried %d times, %v", times, compact.tried, err)
		}
		both := &changing{dualSigner: newDualSigner(t, purpose), left: times}
		_, err = SignSet(t.Context(), both, []byte("receipt"))
		if (err == nil) != valid || both.tried != min(times+1, 2) {
			t.Errorf("a signature set, replaced %d times: tried %d times, %v", times, both.tried, err)
		}
	}
}
