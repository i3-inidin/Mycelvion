// Sealing: every revision has a data key of its own under k09.data (K09 LLD 2.1 and 3.4). Whoever
// deletes the wrapped key deletes the original in every copy and backup of the store.

package originals

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	purpose = "k09.data"
	// What of a revision is sealed; neither can stand in for the other.
	ofContent     = "content"
	ofDescription = "description"
)

// Keeper seals revisions and keeps their originals.
type Keeper struct {
	keys     *keys.Service
	store    *Store
	problems *problem.Catalogue
}

// NewKeeper returns a keeper for a store. The catalogue is the unit's own.
func NewKeeper(service *keys.Service, store *Store, catalogue *problem.Catalogue) *Keeper {
	return &Keeper{service, store, catalogue}
}

// Keep seals content and description of a new revision and stores the content. The revision gets what
// is needed to open them. The name in the store is a hash of the sealed content, so that nothing there
// is ever overwritten and the name reveals nothing about the content.
func (k *Keeper) Keep(
	ctx context.Context, area wire.Area, revision *knowledge.Revision, content []byte, described knowledge.Description,
) error {
	key, err := k.keys.NewDataKey(ctx, purpose, "", binding(revision))
	if err != nil {
		return err
	}
	revision.Key, revision.Wrapped = key.Key, key.Wrapped
	if revision.Description, err = k.describe(key, described); err != nil {
		return err
	}
	sealed, err := key.Seal(content, ofContent)
	if err != nil {
		return k.defect(err)
	}
	revision.Place = fmt.Sprintf("%s/%s/%s", area, revision.Object, hexHash(sealed))
	return k.store.Put(ctx, revision.Place, sealed)
}

// Content returns the original of a revision.
func (k *Keeper) Content(ctx context.Context, revision *knowledge.Revision) ([]byte, error) {
	sealed, err := k.store.Get(ctx, revision.Place)
	if err != nil {
		return nil, err
	}
	return k.open(ctx, revision, sealed, ofContent)
}

// Description returns the description of a revision.
func (k *Keeper) Description(ctx context.Context, revision *knowledge.Revision) (knowledge.Description, error) {
	var described knowledge.Description
	text, err := k.open(ctx, revision, revision.Description, ofDescription)
	if err != nil {
		return described, err
	}
	if err := json.Unmarshal(text, &described); err != nil {
		return described, k.defect(err)
	}
	return described, nil
}

// Describe replaces the description of a revision, e.g. after the item got another name.
func (k *Keeper) Describe(ctx context.Context, revision *knowledge.Revision, described knowledge.Description) error {
	key, err := k.keys.OpenDataKey(ctx, revision.Key, revision.Wrapped, binding(revision))
	if err != nil {
		return err
	}
	revision.Description, err = k.describe(key, described)
	return err
}

// Remove deletes the original at a place.
func (k *Keeper) Remove(ctx context.Context, place string) error {
	return k.store.Delete(ctx, place)
}

// describe seals a description.
func (k *Keeper) describe(key *keys.DataKey, described knowledge.Description) ([]byte, error) {
	text, err := json.Marshal(described)
	if err != nil {
		return nil, k.defect(err)
	}
	sealed, err := key.Seal(text, ofDescription)
	if err != nil {
		return nil, k.defect(err)
	}
	return sealed, nil
}

// open opens a sealed part of a revision.
func (k *Keeper) open(ctx context.Context, revision *knowledge.Revision, sealed []byte, part string) ([]byte, error) {
	if len(revision.Wrapped) == 0 {
		return nil, k.defect(errors.New("the revision has no key any more"))
	}
	key, err := k.keys.OpenDataKey(ctx, revision.Key, revision.Wrapped, binding(revision))
	if err != nil {
		return nil, err
	}
	content, err := key.Open(sealed, part)
	if err != nil {
		return nil, k.defect(fmt.Errorf("%s of %s: %w", part, binding(revision), err))
	}
	return content, nil
}

// binding is what the data key of a revision is bound to.
func binding(revision *knowledge.Revision) string {
	return fmt.Sprintf("object/%s@%d", revision.Object, revision.Number)
}

// defect reports what must not happen: a key or a sealed value that does not fit.
func (k *Keeper) defect(err error) error {
	return k.problems.New("internal.unexpected", problem.WithCause(err))
}
