// Conversations in which a question is being answered.

package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

// dialogue is a conversation in which a question is being answered. It implements
// conversations.Dialogue.
type dialogue struct {
	store        *Store
	lock         *lock
	conversation conversations.Conversation
	earlier      []conversations.Turn
	// fresh says that the database does not have the conversation yet.
	fresh bool
}

// Conversation implements conversations.Dialogue.
func (d *dialogue) Conversation() conversations.Conversation { return d.conversation }

// Earlier implements conversations.Dialogue.
func (d *dialogue) Earlier() []conversations.Turn { return d.earlier }

// begin makes a conversation with its key.
func (s *Store) begin(ctx context.Context, owner conversations.Owner, channel, language string) (*dialogue, error) {
	id := wire.NewID()
	made, err := newLock(ctx, s.keys, id)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	return &dialogue{store: s, lock: made, fresh: true, conversation: conversations.Conversation{
		ID: id, Owner: owner, Channel: channel, Language: language, Created: now, Active: now,
	}}, nil
}

// Begin takes the first question of a new conversation. The conversation exists only when its first
// answer is kept, so a question that fails leaves none behind.
func (s *Store) Begin(
	ctx context.Context, owner conversations.Owner, channel, language string,
) (conversations.Dialogue, error) {
	// Without the database the answer cannot be kept, so nobody should work on one.
	if err := s.database.Read(ctx, func(pgx.Tx) error { return nil }); err != nil {
		return nil, err
	}
	made, err := s.begin(ctx, owner, channel, language)
	if err != nil {
		return nil, err
	}
	made.conversation.Questions = 1
	return made, nil
}

// Continue takes the next question of a conversation. The error is ErrUnknown or ErrFull when it does
// not take one from this person.
func (s *Store) Continue(
	ctx context.Context, owner conversations.Owner, id wire.ID,
) (conversations.Dialogue, error) {
	var found row
	var sealed []sealedTurn
	who := []any{string(id), string(owner.Person), string(owner.Area)}
	err := s.database.Write(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, takeQuestion, append(who, s.Now(), s.questions)...)
		if errors.Is(err, conversations.ErrUnknown) {
			// It takes no question; is it there at all?
			if _, err = one(ctx, tx, selectOwn, who...); err == nil {
				err = conversations.ErrFull
			}
		}
		if err != nil {
			return err
		}
		sealed, err = lastTurns(ctx, tx, id, conversations.Recent)
		return err
	})
	if err != nil {
		return nil, err
	}
	with, err := s.unlock(ctx, &found)
	if err != nil {
		return nil, err
	}
	earlier, err := with.openTurns(sealed)
	if err != nil {
		return nil, err
	}
	return &dialogue{store: s, lock: with, conversation: found.conversation, earlier: earlier}, nil
}

// Keep implements conversations.Dialogue.
func (d *dialogue) Keep(ctx context.Context, turn conversations.Turn, notice conversations.Notice) error {
	content, err := d.lock.sealTurn(ctx, turn)
	if err != nil {
		return err
	}
	title, err := d.lock.seal(ctx, []byte(conversations.Title(turn.Answer.Question)), titlePlace)
	if err != nil {
		return err
	}
	return d.store.database.Write(ctx, func(tx pgx.Tx) error {
		if err := d.grow(ctx, tx, title, turn.Class); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, insertTurn, string(d.conversation.ID), d.conversation.Questions, string(turn.Answer.ID),
			string(turn.Run), turn.Class, content, texts(turn.Answer.Originals()), texts(turn.Preferences))
		if err != nil {
			return err
		}
		return d.store.announcer.Delivered(ctx, tx, turn, notice)
	})
}

// grow writes the conversation with its first turn, or adds to it what a later one says about it.
func (d *dialogue) grow(ctx context.Context, tx pgx.Tx, title []byte, class string) error {
	if d.fresh {
		made := d.conversation
		made.Classes = []string{class}
		return insert(ctx, tx, made, d.lock, title)
	}
	result, err := tx.Exec(ctx, growConversation, string(d.conversation.ID), title, class)
	if err == nil && result.RowsAffected() == 0 {
		return conversations.ErrUnknown
	}
	return err
}
