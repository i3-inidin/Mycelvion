// The data key of a conversation, and what is sealed with it.

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

const (
	// purpose is the key of K18 that wraps the data keys.
	purpose = "k05.data"
	// titlePlace is where a title is sealed for.
	titlePlace = "title"
)

// Keys makes and opens data keys (K18).
type Keys interface {
	NewDataKey(ctx context.Context, purpose, ring, binding string) (*keys.DataKey, error)
	OpenDataKey(ctx context.Context, key wire.KeyRef, wrapped []byte, binding string) (*keys.DataKey, error)
}

// dataKey is an open data key. K18 allows its use for five minutes.
type dataKey interface {
	Seal(data []byte, place string) ([]byte, error)
	Open(sealed []byte, place string) ([]byte, error)
}

// lock seals and opens the content of one conversation. What it seals can be opened only for the same
// conversation and the same place in it.
type lock struct {
	keys Keys
	// binding names the conversation, for K18 and for everything that is sealed.
	binding   string
	reference wire.KeyRef
	wrapped   []byte
	key       dataKey
}

// newLock makes the key of a new conversation.
func newLock(ctx context.Context, from Keys, conversation wire.ID) (*lock, error) {
	binding := "conversation/" + string(conversation)
	made, err := from.NewDataKey(ctx, purpose, "", binding)
	if err != nil {
		return nil, err
	}
	return &lock{from, binding, made.Key, made.Wrapped, made}, nil
}

// openLock opens the key of a conversation that is stored.
func openLock(ctx context.Context, from Keys, stored *row) (*lock, error) {
	binding := "conversation/" + string(stored.conversation.ID)
	key, err := from.OpenDataKey(ctx, stored.key, stored.wrapped, binding)
	if err != nil {
		return nil, err
	}
	return &lock{from, binding, stored.key, stored.wrapped, key}, nil
}

// seal encrypts data for a place in the conversation. If the work on an answer took longer than a key
// may be used, K18 opens it again.
func (l *lock) seal(ctx context.Context, data []byte, place string) ([]byte, error) {
	sealed, err := l.key.Seal(data, l.binding+"/"+place)
	if !errors.Is(err, keys.ErrExpired) {
		return sealed, err
	}
	again, err := l.keys.OpenDataKey(ctx, l.reference, l.wrapped, l.binding)
	if err != nil {
		return nil, err
	}
	l.key = again
	return l.key.Seal(data, l.binding+"/"+place)
}

// open decrypts what was sealed for a place in the conversation.
func (l *lock) open(sealed []byte, place string) ([]byte, error) {
	return l.key.Open(sealed, l.binding+"/"+place)
}

// sealTurn returns the content of a turn as the database keeps it: without the text of sources.
func (l *lock) sealTurn(ctx context.Context, turn conversations.Turn) ([]byte, error) {
	content, err := json.Marshal(turn.Answer.Kept())
	if err != nil {
		return nil, fmt.Errorf("answer for the conversation: %w", err)
	}
	return l.seal(ctx, content, answerPlace(turn.Answer.ID))
}

// openTurns reads sealed turns as K05 gives them out and works with them: without what is held back.
func (l *lock) openTurns(sealed []sealedTurn) ([]conversations.Turn, error) {
	turns, err := l.openWhole(sealed)
	for index := range turns {
		turns[index].Answer = turns[index].Answer.Withhold(identifiers(sealed[index].withheld))
	}
	return turns, err
}

// openStored reads sealed turns for a person who wants to know everything that is stored about them: with what
// is held back, and with how much that is (K05 LLD 3.3).
func (l *lock) openStored(sealed []sealedTurn) ([]conversations.Turn, error) {
	turns, err := l.openWhole(sealed)
	for index := range turns {
		answer := &turns[index].Answer
		given := answer.Withhold(identifiers(sealed[index].withheld))
		answer.WithheldClaims, answer.WithheldContradictions = given.WithheldClaims, given.WithheldContradictions
	}
	return turns, err
}

// openWhole reads sealed turns as they are stored.
func (l *lock) openWhole(sealed []sealedTurn) ([]conversations.Turn, error) {
	turns := make([]conversations.Turn, len(sealed))
	for index, each := range sealed {
		content, err := l.open(each.content, answerPlace(each.answer))
		if err != nil {
			return nil, fmt.Errorf("answer %s: %w", each.answer, err)
		}
		turns[index].Run, turns[index].Class = each.run, each.class
		turns[index].Preferences = identifiers(each.preferences)
		if json.Unmarshal(content, &turns[index].Answer) != nil {
			// The reason could have a part of the content.
			return nil, fmt.Errorf("answer %s was not written by a program like this one", each.answer)
		}
	}
	return turns, nil
}

// answerPlace is where an answer is sealed for.
func answerPlace(answer wire.ID) string { return "answer/" + string(answer) }
