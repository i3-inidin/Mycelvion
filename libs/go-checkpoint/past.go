// Checkpoints by a key that K18 has locked (K13 LLD 4.1). Whoever stole the key can have signed them as well, so such a
// checkpoint is good for an accusation, and for nothing else until K18 confirms that it has made the signatures: a
// tree that does not contain it is wrong, but nobody goes on from it.

package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// Opened is a checkpoint whose two signatures hold.
type Opened struct {
	Checkpoint

	// By are the keys that made them, first the classical and then the post-quantum one.
	By []jose.PublicKey
	// Locked are those of them that K18 has locked. If there is none, the checkpoint counts.
	Locked []jose.LockedKey

	claims []jose.Claim
}

// OpenPast is OpenWith for the component that signs checkpoints: when nobody publishes the key of a signature, it also
// looks among the keys that are locked. A note that was changed is ErrInvalid. When a key is not even locked, the error
// is jose.ErrUnconfirmed: K18 can have forgotten a new key after a restore, so that is no proof of a forgery.
func OpenPast(ctx context.Context, keys jose.Keys, past jose.Past, signed []byte, origin string) (Opened, error) {
	var opened Opened
	var published []jose.PublicKey
	err := keys(ctx, func(set jose.KeySet) (err error) {
		published = set.All()
		opened, err = OpenAmong(signed, origin, published, nil)
		return err
	})
	if !errors.Is(err, jose.ErrUnknownKey) {
		return opened, err
	}
	locked, err := past.LockedKeys(ctx) // after the published ones, so that no key is missing in both
	if err != nil {
		return Opened{}, fmt.Errorf("read the locked keys: %w", err)
	}
	return OpenAmong(signed, origin, published, locked)
}

// OpenAmong is OpenPast for whoever has read the keys already, first the published and then the locked ones. The error
// about a key in neither list wraps jose.ErrUnknownKey, too.
func OpenAmong(
	signed []byte, origin string, published []jose.PublicKey, locked []jose.LockedKey,
) (Opened, error) {
	known, past := make([]jose.PublicKey, 0, len(published)+len(locked)), map[string]jose.LockedKey{}
	for _, key := range locked {
		past[key.Thumbprint()] = key
	}
	for _, key := range published {
		if _, isLocked := past[key.Thumbprint()]; !isLocked {
			known = append(known, key)
		}
	}
	for _, key := range past {
		known = append(known, key.PublicKey)
	}
	said, claims, err := open(signed, origin, known)
	if errors.Is(err, jose.ErrUnknownKey) {
		// Not ErrInvalid: nothing shows that the note was changed.
		return Opened{}, fmt.Errorf("%w: K18 does not know its key: %w: %v", jose.ErrUnconfirmed, jose.ErrUnknownKey, err)
	}
	if err != nil {
		return Opened{}, err
	}
	opened := Opened{Checkpoint: said, claims: claims}
	for _, claim := range claims {
		opened.By = append(opened.By, claim.Key)
		if key, isLocked := past[claim.Key.Thumbprint()]; isLocked {
			opened.Locked = append(opened.Locked, key)
		}
	}
	return opened, nil
}

// Confirm asks K18 whether it has made the signatures. It is needed when a key is locked. The error wraps
// jose.ErrUnconfirmed when K18 has no record of them; after any other error nobody knows yet.
func (o Opened) Confirm(ctx context.Context, past jose.Past) (jose.Confirmation, error) {
	confirmed, err := past.Confirm(ctx, o.claims)
	if err != nil {
		names := make([]string, len(o.Locked))
		for index, key := range o.Locked {
			names[index] = key.KeyID
		}
		return jose.Confirmation{}, fmt.Errorf("the checkpoint of %d entries, whose key %s is locked: %w", o.Size,
			strings.Join(names, ", "), err)
	}
	return confirmed, nil
}
