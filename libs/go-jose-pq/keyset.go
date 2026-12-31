// Key sets as the key service publishes them (contract k18.verification-keys.v1).

package jose

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
)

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

// Len returns the number of keys.
func (s KeySet) Len() int {
	return len(s.keys)
}
