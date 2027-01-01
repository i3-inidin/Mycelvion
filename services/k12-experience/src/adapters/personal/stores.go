// Package personal opens the personal stores of people (K12 LLD 2.3). K18 unwraps the key of a store
// only for a request that carries the token of its person. So nobody else gets in, K12 itself included,
// and no unwrapped key outlives the request.
package personal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

// purpose has a ring for each person in K18.
const purpose = "k12.user"

var (
	// ErrUnproven is wrapped when K18 has accepted the end of a ring and the evidence chain does not have it yet.
	ErrUnproven = errors.New("the end of the ring is not proven yet")
	// ErrNoRing is wrapped when K18 does not know the key of a store, because a restore has lost it.
	ErrNoRing = errors.New("K18 does not know the key of the store")
	// errDeleted is returned when somebody deletes an entry in the moment in which it is added twice.
	errDeleted = errors.New("the entry was deleted while it was added")
	// errLost is returned for a store that nobody can ever open again. It is deleted then.
	errLost = errors.New("the ring of the store is destroyed")
)

// Keys creates and destroys rings, and wraps and unwraps data keys; keys.Service does.
type Keys interface {
	CreateRing(ctx context.Context, ring keys.Ring) error
	DestroyRing(ctx context.Context, ring keys.Ring, order keys.Destruction) (keys.Certificate, error)
	NewDataKey(ctx context.Context, purpose, ring, binding string) (*keys.DataKey, error)
	OpenDataKey(ctx context.Context, key wire.KeyRef, wrapped []byte, binding string) (*keys.DataKey, error)
}

// Rows keeps what is sealed; postgres.Store does.
type Rows interface {
	Personal(ctx context.Context, person wire.Pseudonym) (entries.Store, bool, error)
	AddPersonal(ctx context.Context, person wire.Pseudonym, key wire.KeyRef, wrapped []byte) error
	AddEntry(ctx context.Context, person wire.Pseudonym, kept entries.Kept) (bool, error)
	ChangeEntry(ctx context.Context, person wire.Pseudonym, id wire.ID, sealed []byte) (bool, error)
	DeleteEntry(ctx context.Context, person wire.Pseudonym, id wire.ID) (bool, error)
	DeletePersonal(ctx context.Context, person wire.Pseudonym, process wire.ID) error
	DeleteLost(ctx context.Context, person wire.Pseudonym, key wire.KeyRef) error
}

// Stores opens personal stores. The person of every method but End is the subject of the request's token.
type Stores struct {
	keys Keys
	rows Rows
	log  *slog.Logger
	now  func() time.Time
}

// New returns the personal stores of an installation. The log never names a person.
func New(keys Keys, rows Rows, log *slog.Logger, now func() time.Time) *Stores {
	return &Stores{keys, rows, log, now}
}

// content is what is sealed of an entry. The hash is that of the instruction in the request, which a
// repeat must match.
type content struct {
	Entry   entries.Entry `json:"entry"`
	Request wire.Hash     `json:"request"`
}

// Entries returns everything in the store of a person, the newest first. Who has never written has no
// store, and nothing is remembered then. That is also so after the ring of the person was destroyed.
func (s *Stores) Entries(ctx context.Context, person wire.Pseudonym) ([]entries.Entry, error) {
	store, _, err := s.rows.Personal(ctx, person)
	if err != nil {
		return nil, err
	}
	list := make([]entries.Entry, 0, len(store.Entries))
	if len(store.Entries) == 0 {
		return list, nil
	}
	key, err := s.unlock(ctx, person, store)
	if errors.Is(err, errLost) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	for _, kept := range store.Entries {
		found, err := open(key, person, kept)
		if err != nil {
			return nil, err
		}
		list = append(list, found.Entry)
	}
	entries.Newest(list)
	return list, nil
}

// Add keeps an instruction. The first one of a person creates their ring, with their token. A repeat of
// a request returns the entry it has made.
func (s *Stores) Add(
	ctx context.Context, person wire.Pseudonym, request string, said entries.Instruction,
) (entries.Entry, error) {
	store, key, err := s.enter(ctx, person)
	if err != nil {
		return entries.Entry{}, err
	}
	canonical, err := wire.Canonical(said)
	if err != nil {
		return entries.Entry{}, err
	}
	added := content{Entry: said.Entry(wire.At(s.now())), Request: wire.SHA256(canonical)}
	if before, found := store.For(request); found {
		return repeated(key, person, before, added.Request)
	}
	sealed, err := seal(key, person, added)
	if err != nil {
		return entries.Entry{}, err
	}
	fresh, err := s.rows.AddEntry(ctx, person, entries.Kept{ID: added.Entry.ID, Request: request, Sealed: sealed})
	if err != nil || fresh {
		return added.Entry, err
	}
	// The same request came twice at the same time, and the other one was faster.
	store, _, err = s.rows.Personal(ctx, person)
	if err != nil {
		return entries.Entry{}, err
	}
	before, found := store.For(request)
	if !found {
		return entries.Entry{}, errDeleted
	}
	return repeated(key, person, before, added.Request)
}

// enter returns the store of a person with its key, and creates both for the first entry. After a store
// that is lost the person begins a new one.
func (s *Stores) enter(ctx context.Context, person wire.Pseudonym) (entries.Store, *keys.DataKey, error) {
	store, key, err := s.entered(ctx, person)
	if errors.Is(err, errLost) {
		return s.entered(ctx, person)
	}
	return store, key, err
}

func (s *Stores) entered(ctx context.Context, person wire.Pseudonym) (entries.Store, *keys.DataKey, error) {
	store, found, err := s.rows.Personal(ctx, person)
	if err == nil && !found {
		store, err = s.create(ctx, person)
	}
	if err != nil {
		return store, nil, err
	}
	key, err := s.unlock(ctx, person, store)
	return store, key, err
}

// unlock returns the key of a store. When K18 says that the ring is destroyed, and not only locked, nobody
// can open the store any more, and it is deleted. One that the person has begun since has another key.
func (s *Stores) unlock(ctx context.Context, person wire.Pseudonym, store entries.Store) (*keys.DataKey, error) {
	key, err := s.keys.OpenDataKey(ctx, store.Key, store.Wrapped, binding(person))
	if refused, known := client.Received(err); !known || !refused.HasReason("forbidden.destroyed") {
		return key, err
	}
	if err := s.rows.DeleteLost(ctx, person, store.Key); err != nil {
		return nil, err
	}
	s.log.WarnContext(ctx, "a personal store was deleted, because its ring is destroyed")
	return nil, errLost
}

// create makes the ring and the data key of a person. When two first entries come at the same time, the
// key of the faster one counts.
func (s *Stores) create(ctx context.Context, person wire.Pseudonym) (entries.Store, error) {
	ring := keys.Ring{Purpose: purpose, Holder: person}
	if err := s.keys.CreateRing(ctx, ring); err != nil {
		return entries.Store{}, err
	}
	key, err := s.keys.NewDataKey(ctx, purpose, ring.ID(), binding(person))
	if err != nil {
		return entries.Store{}, err
	}
	if err := s.rows.AddPersonal(ctx, person, key.Key, key.Wrapped); err != nil {
		return entries.Store{}, err
	}
	store, _, err := s.rows.Personal(ctx, person)
	return store, err
}

// Change gives an entry another text. An empty text leaves the entry as it is.
func (s *Stores) Change(
	ctx context.Context, person wire.Pseudonym, id wire.ID, text string,
) (entries.Entry, error) {
	store, _, err := s.rows.Personal(ctx, person)
	if err != nil {
		return entries.Entry{}, err
	}
	place := slices.IndexFunc(store.Entries, func(kept entries.Kept) bool { return kept.ID == id })
	if place < 0 {
		return entries.Entry{}, entries.ErrUnknown
	}
	key, err := s.unlock(ctx, person, store)
	if errors.Is(err, errLost) {
		err = entries.ErrUnknown
	}
	if err != nil {
		return entries.Entry{}, err
	}
	found, err := open(key, person, store.Entries[place])
	if err != nil || text == "" {
		return found.Entry, err
	}
	found.Entry.Text, found.Entry.Changed = text, wire.At(s.now())
	sealed, err := seal(key, person, found)
	if err != nil {
		return entries.Entry{}, err
	}
	changed, err := s.rows.ChangeEntry(ctx, person, id, sealed)
	if err == nil && !changed {
		err = entries.ErrUnknown
	}
	return found.Entry, err
}

// Delete deletes an entry. It needs no key, so it works without K18.
func (s *Stores) Delete(ctx context.Context, person wire.Pseudonym, id wire.ID) error {
	deleted, err := s.rows.DeleteEntry(ctx, person, id)
	if err == nil && !deleted {
		return entries.ErrUnknown
	}
	return err
}

// End destroys the ring of a person and deletes their store. No token is needed for that, because
// nothing is opened. The process stands for it in K18, and asked is when K17 said that no legal hold
// covers the person; K18 asks once more. The store goes only when the evidence chain has the end of its key:
// otherwise a backup of K18 can bring the key back, and nobody but K12 would ask again (K18 LLD 6.2). That is
// so until K18 has written its entry, and when a restore has lost the ring or the newest version of its key.
func (s *Stores) End(ctx context.Context, person wire.Pseudonym, process wire.ID, asked time.Time) error {
	store, found, err := s.rows.Personal(ctx, person)
	if err != nil || !found {
		return err
	}
	order := keys.Destruction{Reason: "retention_end", Request: process, Checked: asked}
	made, err := s.keys.DestroyRing(ctx, keys.Ring{Purpose: purpose, Holder: person}, order)
	if refused, known := client.Received(err); known && refused.HasReason("invalid.not_found") {
		return fmt.Errorf("%w: %w", ErrNoRing, err)
	}
	if err != nil {
		return err
	}
	if !made.Names(store.Key) {
		return fmt.Errorf("%w: its certificate names only others", ErrNoRing)
	}
	if made.Evidence == (wire.EvidenceRef{}) {
		return fmt.Errorf("%w: its state is %.20q", ErrUnproven, made.State)
	}
	return s.rows.DeletePersonal(ctx, person, process)
}

// repeated returns the entry that a request has made before, if it has asked for the same.
func repeated(
	key *keys.DataKey, person wire.Pseudonym, before entries.Kept, request wire.Hash,
) (entries.Entry, error) {
	found, err := open(key, person, before)
	if err == nil && found.Request != request {
		err = entries.ErrOther
	}
	return found.Entry, err
}

// binding ties the data key of a store to its person.
func binding(person wire.Pseudonym) string { return "k12.personal/" + string(person) }

// place names where an entry is sealed, so that nobody can exchange rows.
func place(person wire.Pseudonym, id wire.ID) string {
	return binding(person) + "/" + string(id)
}

// seal returns an entry as it goes into the database.
func seal(key *keys.DataKey, person wire.Pseudonym, sealed content) ([]byte, error) {
	text, err := json.Marshal(sealed)
	if err != nil {
		return nil, err
	}
	return key.Seal(text, place(person, sealed.Entry.ID))
}

// open returns what seal has sealed.
func open(key *keys.DataKey, person wire.Pseudonym, kept entries.Kept) (found content, err error) {
	text, err := key.Open(kept.Sealed, place(person, kept.ID))
	if err != nil {
		return found, err
	}
	return found, json.Unmarshal(text, &found)
}
