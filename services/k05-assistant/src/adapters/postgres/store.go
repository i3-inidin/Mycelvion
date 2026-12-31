// Package postgres keeps conversations in the unit's own database (K05 LLD 3.1). What people ask and
// what the assistant answers is sealed with a data key for each conversation: the database knows who
// asked when, but never what.
package postgres

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"io/fs"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

const (
	// opening is how many keys are opened at a time for a list of titles.
	opening = 8
	// lowest and highest are the ends of all identifiers.
	lowest  = "00000000-0000-0000-0000-000000000000"
	highest = "ffffffff-ffff-ffff-ffff-ffffffffffff"
)

// Announcer tells other components of an answer, and that somebody has rated one. What it writes into the
// transaction exists exactly when the answer is kept.
type Announcer interface {
	Delivered(ctx context.Context, tx pgx.Tx, turn conversations.Turn, notice conversations.Notice) error
	Rated(ctx context.Context, tx pgx.Tx, given rating.Rating) error
}

// Store keeps conversations.
type Store struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	database  *store.Store
	keys      Keys
	announcer Announcer
	// questions is how many a conversation takes.
	questions int
}

// New returns the store in a database that has the schema of Migrations.
func New(database *store.Store, keys Keys, announcer Announcer, questions int) *Store {
	return &Store{Now: time.Now, database: database, keys: keys, announcer: announcer, questions: questions}
}

// Start begins a conversation without a question.
func (s *Store) Start(
	ctx context.Context, owner conversations.Owner, channel, language string,
) (conversations.Conversation, error) {
	made, err := s.begin(ctx, owner, channel, language)
	if err != nil {
		return conversations.Conversation{}, err
	}
	err = s.database.Write(ctx, func(tx pgx.Tx) error { return insert(ctx, tx, made.conversation, made.lock, nil) })
	if err != nil {
		return conversations.Conversation{}, err
	}
	return made.conversation, nil
}

// List returns open conversations of a person in an area, the newest first, beginning after one.
func (s *Store) List(
	ctx context.Context, owner conversations.Owner, before wire.ID, most int,
) ([]conversations.Conversation, error) {
	var found []row
	err := s.database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = collect(ctx, tx, selectPage, string(owner.Person), string(owner.Area),
			cmp.Or(string(before), highest), most)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.readTitles(ctx, found); err != nil {
		return nil, err
	}
	listed := make([]conversations.Conversation, len(found))
	for index, each := range found {
		listed[index] = each.conversation
	}
	return listed, nil
}

// readTitles opens the titles of several conversations. Each has a key of its own.
func (s *Store) readTitles(ctx context.Context, found []row) error {
	var group sync.WaitGroup
	places, faults := make(chan struct{}, opening), make([]error, len(found))
	for index := range found {
		if len(found[index].title) == 0 {
			continue
		}
		places <- struct{}{}
		group.Go(func() {
			defer func() { <-places }()
			_, faults[index] = s.unlock(ctx, &found[index])
		})
	}
	group.Wait()
	return errors.Join(faults...)
}

// Read returns an open conversation with all its turns, the oldest first.
func (s *Store) Read(
	ctx context.Context, owner conversations.Owner, id wire.ID,
) (conversations.Conversation, []conversations.Turn, error) {
	var found row
	var sealed []sealedTurn
	err := s.database.Read(ctx, func(tx pgx.Tx) (err error) {
		if found, err = one(ctx, tx, selectOwn, string(id), string(owner.Person), string(owner.Area)); err != nil {
			return err
		}
		sealed, err = lastTurns(ctx, tx, id, found.conversation.Questions)
		return err
	})
	if err != nil {
		return conversations.Conversation{}, nil, err
	}
	turns, err := s.content(ctx, &found, sealed, (*lock).openTurns)
	return found.conversation, turns, err
}

// content opens what is said in a conversation: its title, and the turns in the way of open. Without a question
// there is neither.
func (s *Store) content(
	ctx context.Context, found *row, sealed []sealedTurn,
	open func(with *lock, sealed []sealedTurn) ([]conversations.Turn, error),
) ([]conversations.Turn, error) {
	if len(sealed) == 0 {
		return nil, nil
	}
	with, err := s.unlock(ctx, found)
	if err != nil {
		return nil, err
	}
	return open(with, sealed)
}

// unlock opens the key of a conversation and reads its title.
func (s *Store) unlock(ctx context.Context, found *row) (*lock, error) {
	with, err := openLock(ctx, s.keys, found)
	if err != nil || len(found.title) == 0 {
		return with, err
	}
	title, err := with.open(found.title, titlePlace)
	if err != nil {
		return nil, err
	}
	found.conversation.Title = string(title)
	return with, nil
}
