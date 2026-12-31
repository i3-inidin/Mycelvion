// Key sets as the key service publishes them (contract k18.verification-keys.v1).

package jose

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

var (
	// ErrUnknownKey is wrapped when a key set does not have the key of a signature and the key can be newer than
	// the set. It wraps ErrKey: whoever has no newer set refuses the signature.
	ErrUnknownKey = fmt.Errorf("not in the key set: %w", ErrKey)
	// ErrNoKeys is wrapped when nobody could say which keys count. The signature is neither right nor wrong then,
	// so this is a halt and never a refusal.
	ErrNoKeys = errors.New("the verification keys are missing")
)

// Keys runs a check with the verification keys of one purpose and returns its error. When the check ends with
// ErrUnknownKey, it runs once more with keys that were read after the call had begun, because after an emergency
// rotation a new key signs at once (K18 LLD 4.7). So a check must change nothing. Without keys the error is
// ErrNoKeys. keys.Cache of go-trust does this for keys that K18 or K02 publishes.
type Keys func(ctx context.Context, check func(KeySet) error) error

// VerifyCompact checks a compact JWS with these keys (KeysOf); the expectation needs no Key of its own.
func (k Keys) VerifyCompact(ctx context.Context, token, purpose string, expected Expectation) (Message, error) {
	var message Message
	err := k(ctx, func(set KeySet) (err error) {
		expected.Key = KeysOf(set, purpose)
		message, err = VerifyCompact(token, expected)
		return err
	})
	return message, err
}

// KeySet holds verification keys by their identifier.
type KeySet struct {
	keys map[string]PublicKey
}

// NewKeySet collects keys; of two keys with the same identifier the later one is refused.
func NewKeySet(keys ...PublicKey) (KeySet, error) {
	set := KeySet{keys: make(map[string]PublicKey, len(keys))}
	for _, key := range keys {
		if _, exists := set.keys[key.KeyID]; exists || key.KeyID == "" {
			return KeySet{}, fmt.Errorf("key identifier %.120q is empty or used twice: %w", key.KeyID, ErrKey)
		}
		set.keys[key.KeyID] = key
	}
	return set, nil
}

// ParseKeySet reads a JWK set. One unusable key makes the whole set unusable, because a verifier
// must not silently work with fewer keys than were published.
func ParseKeySet(data []byte) (KeySet, error) {
	var document struct {
		Keys []PublicKey `json:"keys"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return KeySet{}, fmt.Errorf("read key set: %w", err)
	}
	return NewKeySet(document.Keys...)
}

// MarshalJSON writes the set as a JWK set in the order of the identifiers, for a component that
// publishes keys of the key service.
func (s KeySet) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string][]PublicKey{"keys": s.All()})
}

// All returns the keys in the order of their identifiers, for signatures that do not say with which key
// they were made.
func (s KeySet) All() []PublicKey {
	return slices.SortedFunc(maps.Values(s.keys), func(one, other PublicKey) int {
		return strings.Compare(one.KeyID, other.KeyID)
	})
}

// Find returns the key with an identifier.
func (s KeySet) Find(keyID string) (PublicKey, bool) {
	key, found := s.keys[keyID]
	return key, found
}

// Active returns the key the key service signs with for an algorithm.
func (s KeySet) Active(algorithm Algorithm) (PublicKey, bool) {
	for _, key := range s.keys {
		if key.Active && key.Algorithm == algorithm {
			return key, true
		}
	}
	return PublicKey{}, false
}

// Check is Keys for a set that never changes, such as that of a test.
func (s KeySet) Check(_ context.Context, check func(KeySet) error) error {
	return check(s)
}

// missing returns the error about a key that is not in the set. Versions of a key only grow, and one that was
// replaced in the usual way stays in the set. So one that is older than another version in the set is locked or
// destroyed, and a newer set would not have it either.
func (s KeySet) missing(keyID string) error {
	name, version, valid := splitVersion(keyID)
	if !valid {
		return fmt.Errorf("key %.120q is no key of the key service: %w", keyID, ErrKey)
	}
	for known := range s.keys {
		if of, number, versioned := splitVersion(known); versioned && of == name && number > version {
			return fmt.Errorf("key %.120q counts no more, there is %.120q: %w", keyID, known, ErrKey)
		}
	}
	return fmt.Errorf("key %.120q: %w", keyID, ErrUnknownKey)
}

// splitVersion splits a key reference (<purpose>/<key>@<version>) before its version.
func splitVersion(keyID string) (name string, version uint32, valid bool) {
	at := strings.LastIndexByte(keyID, '@')
	if at < 0 || !strings.Contains(keyID[:at], "/") {
		return "", 0, false
	}
	number, err := strconv.ParseUint(keyID[at+1:], 10, 32)
	return keyID[:at], uint32(number), err == nil && strconv.FormatUint(number, 10) == keyID[at+1:]
}

// Len returns the number of keys.
func (s KeySet) Len() int {
	return len(s.keys)
}
