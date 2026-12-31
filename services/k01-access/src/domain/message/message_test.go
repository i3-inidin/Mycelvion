package message

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestEverybodyGetsATextTheyCanRead(t *testing.T) {
	content := Content{Language: "en", Texts: map[string]Wording{"de": {}, "de-AT": {}, "en": {}, "fr-CA": {}}}
	for reader, wanted := range map[string]string{
		"de": "de", "de-AT": "de-AT", "de-CH": "de", "fr": "fr-CA", "fr-FR": "fr-CA", "et": "en", "": "en", "d": "en",
	} {
		if found := content.For(reader); found != wanted {
			t.Errorf("who reads %q gets %q, expected %q", reader, found, wanted)
		}
	}
	if found := (Content{Title: "Check the invoice"}).For("de"); found != "" {
		t.Errorf("a title has the language %q", found)
	}
}

func TestWhatK01DoesNotTake(t *testing.T) {
	now := time.Now()
	texts := Content{Language: "de", Texts: map[string]Wording{"de": {}}}
	for name, each := range map[string]struct {
		content Content
		kind    Kind
		ahead   time.Duration
		wanted  error
	}{
		"a text":                   {texts, Text, time.Hour, nil},
		"a task":                   {Content{Title: "Check"}, Task, time.Hour, nil},
		"the longest":              {texts, Text, 90 * 24 * time.Hour, nil},
		"too long":                 {texts, Text, 90*24*time.Hour + time.Hour, ErrUntil},
		"over":                     {texts, Text, -time.Second, ErrUntil},
		"nothing for all the rest": {Content{Language: "en", Texts: texts.Texts}, Text, time.Hour, ErrLanguage},
	} {
		given := Message{Content: each.content, Kind: each.kind, Until: wire.At(now.Add(each.ahead))}
		if err := given.Check(now); err != each.wanted {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARateKeepsPeopleApart(t *testing.T) {
	start := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	given := Message{Recipients: make([]wire.Pseudonym, 3)}
	if each, next := given.Times(start); !slices.Equal(each, []time.Time{start, start, start}) || next != nil {
		t.Errorf("without a rate: %v, then %v", each, next)
	}
	given.Rate = 30
	each, next := given.Times(start)
	wanted := []time.Time{start, start.Add(2 * time.Second), start.Add(4 * time.Second)}
	if !slices.Equal(each, wanted) || next == nil || !next.Equal(start.Add(6*time.Second)) {
		t.Errorf("with 30 in a minute: %v, then %v", each, next)
	}
}
