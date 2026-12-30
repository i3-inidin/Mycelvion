package personal_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal/personaltest"
)

const (
	person   = "p-00000000000000000000000001"
	external = "x-00000000000000000000000002"
	name     = "Erika Mustermann"
)

// draft returns an entry about two people.
func draft(approver string) intake.Draft {
	return intake.Draft{
		Key: "1", Retention: "long",
		Entry: entry.Entry{Type: "h.approval", Version: 1, Run: wire.NewID(), Fields: jsontext.Value(`{}`)},
		Persons: []intake.Person{
			{Pseudonym: person, Fields: jsontext.Value(`{"approver":"` + approver + `"}`)},
			{Pseudonym: external, Fields: jsontext.Value(`{"approver":"-"}`)},
		},
	}
}

// seal returns the entry of a draft as it is stored now.
func seal(t *testing.T, from personal.Keys, of intake.Draft) entry.Entry {
	t.Helper()
	parts, err := personal.Prepare(t.Context(), from, of)
	if err != nil {
		t.Fatal(err)
	}
	stored := of.Entry
	stored.Time, stored.Previous = wire.Now(), entry.Empty
	if err := parts.SealInto(&stored); err != nil {
		t.Fatal(err)
	}
	return stored
}

// Time in a test begins with the year 2000.
func TestEveryPersonHasAPartUnderTheirOwnRing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stored := seal(t, personaltest.New(), draft(name))
		if len(stored.PersonalParts) != 2 {
			t.Fatalf("%d parts", len(stored.PersonalParts))
		}
		first, second := stored.PersonalParts[0], stored.PersonalParts[1]
		if first.Ring != "k13.person/"+person+"/2000/long" || second.Ring != "k13.person/"+external+"/2000/long" {
			t.Errorf("rings %s and %s", first.Ring, second.Ring)
		}
		if first.Person() != person || second.Person() != external || bytes.Equal(first.WrappedKey, second.WrappedKey) {
			t.Errorf("parts %+v", stored.PersonalParts)
		}
		content, err := stored.Canonical()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(content, []byte(name)) {
			t.Error("the name can be read")
		}
		read, err := entry.Parse(content)
		if err != nil || !bytes.Equal(read.PersonalParts[0].Ciphertext, first.Ciphertext) {
			t.Errorf("read back: %v", err)
		}
	})
}

func TestAPartOpensOnlyWhereItWasSealed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from, of := personaltest.New(), draft(name)
		stored := seal(t, from, of)
		if same, err := personal.Same(t.Context(), from, of, stored); err != nil || !same {
			t.Errorf("the same content: %v, %v", same, err)
		}
		if same, err := personal.Same(t.Context(), from, draft("Max Mustermann"), stored); err != nil || same {
			t.Errorf("other content: %v, %v", same, err)
		}
		moved, renamed := stored, stored
		moved.Previous, renamed.Type = entry.Leaf(nil), "k18.feature"
		for change, elsewhere := range map[string]entry.Entry{"place": moved, "type": renamed} {
			if _, err := personal.Same(t.Context(), from, of, elsewhere); err == nil {
				t.Errorf("the part opens with another %s", change)
			}
		}
	})
}

// expired is a key that was held for too long.
type expired struct{ personal.Keys }

func (e expired) New(ctx context.Context, ring keys.Ring, area wire.Area, binding string) (personal.Key, error) {
	made, err := e.Keys.New(ctx, ring, area, binding)
	made.Cipher = old{}
	return made, err
}

// old is a cipher that may not be used any more.
type old struct{}

func (old) Seal([]byte, string) ([]byte, error) { return nil, keys.ErrExpired }

func (old) Open([]byte, string) ([]byte, error) { return nil, keys.ErrExpired }

func TestOutdatedKeysAreNotUsed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for name, test := range map[string]struct {
			from  personal.Keys
			after time.Duration
		}{
			"another year":  {personaltest.New(), 366 * 24 * time.Hour},
			"held too long": {expired{personaltest.New()}, 0},
		} {
			parts, err := personal.Prepare(t.Context(), test.from, draft(name))
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(test.after)
			stored := entry.Entry{Type: "h.approval", Time: wire.Now(), Previous: entry.Empty}
			if err := parts.SealInto(&stored); !errors.Is(err, personal.ErrOutdated) || stored.PersonalParts != nil {
				t.Errorf("%s: %v, parts %+v", name, err, stored.PersonalParts)
			}
		}
	})
}

func TestAnEntryAboutNobodyNeedsNoKey(t *testing.T) {
	from := personaltest.New()
	from.Answer(0, errors.New("K18 does not answer"))
	stored := seal(t, from, intake.Draft{Entry: entry.Entry{Type: "f.question", Version: 1}})
	if stored.PersonalParts != nil {
		t.Errorf("parts %+v", stored.PersonalParts)
	}
}
