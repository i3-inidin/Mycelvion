// Tests of the placeholders.

package masking

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// words finds words by their kind, wherever they stand.
type words map[string]string

func (w words) Find(_ context.Context, texts []string) ([][]Finding, error) {
	found := make([][]Finding, len(texts))
	for index, text := range texts {
		for word, kind := range w {
			for start := 0; ; {
				place := strings.Index(text[start:], word)
				if place < 0 {
					break
				}
				start += place + len(word)
				found[index] = append(found[index], Finding{start - len(word), start, kind})
			}
		}
	}
	return found, nil
}

// answers is a finder that always answers the same.
type answers struct {
	found [][]Finding
	err   error
}

func (a answers) Find(context.Context, []string) ([][]Finding, error) { return a.found, a.err }

func TestAValueHasOnePlaceholder(t *testing.T) {
	texts := []string{"Anna wrote to Ben.", "Ben calls Anna: 0123.", "Nobody <PERSON_7> <PHONE_x>", " "}
	mask, err := Of(t.Context(), words{"Anna": "PERSON", "Ben": "PERSON", "0123": "PHONE"}, texts, true)
	if err != nil {
		t.Fatal(err)
	}
	masked := make([]string, len(texts))
	for index, text := range texts {
		masked[index] = mask.Text(text)
		if back := mask.Restore(masked[index], false); back != text {
			t.Errorf("%q comes back as %q", text, back)
		}
	}
	// The numbers begin above the 7.
	expected := []string{
		"<PERSON_8> wrote to <PERSON_9>.", "<PERSON_9> calls <PERSON_8>: <PHONE_1>.", texts[2], " ",
	}
	if !slices.Equal(masked, expected) {
		t.Errorf("masked %q", masked)
	}
	if text := mask.Restore("<PERSON_7> and <PERSON_10> know <PERSON_9>", false); text !=
		"<PERSON_7> and <PERSON_10> know Ben" {
		t.Errorf("a placeholder of somebody else: %q", text)
	}
}

func TestWhatOverlapsIsOneValue(t *testing.T) {
	text := "Write to Anna.Schmidt@example.org, Main Street 5"
	findings := []Finding{
		{35, 48, "ADDRESS"}, {9, 21, "PERSON"}, {9, 33, "EMAIL"}, {14, 21, "PERSON"}, {40, 48, "ID"},
	}
	mask, err := Of(t.Context(), answers{found: [][]Finding{findings}}, []string{text}, false)
	if err != nil || mask.Text(text) != "Write to <EMAIL>, <ADDRESS>" {
		t.Errorf("masked %q, %v", mask.Text(text), err)
	}
}

func TestWithoutFindingsThereIsNoMask(t *testing.T) {
	away := errors.New("away")
	for _, finder := range []answers{
		{err: away}, {}, {found: [][]Finding{{{0, 9, "PERSON"}}}}, {found: [][]Finding{{{-1, 1, "PERSON"}}}},
	} {
		if mask, err := Of(t.Context(), finder, []string{"text"}, true); err == nil {
			t.Errorf("%+v gives %+v", finder, mask)
		}
	}
	if _, err := Of(t.Context(), answers{err: away}, []string{"", "\n"}, true); err != nil {
		t.Errorf("without a text: %v", err)
	}
}

func TestAPlaceholderComesInParts(t *testing.T) {
	mask, err := Of(t.Context(), words{"Anna": "PERSON", "A\n5\"": "ADDRESS"}, []string{"Anna", "A\n5\""}, true)
	if err != nil {
		t.Fatal(err)
	}
	const answer = `a < b, <PERSON_1>! <PERS <PERSON_2><ADDRESS_1> <`
	for size := 1; size <= len(answer); size++ {
		stream, text := mask.Stream(false), ""
		for part := range slices.Chunk([]byte(answer), size) {
			text += stream.Take(string(part))
		}
		if text += stream.Rest(); text != "a < b, Anna! <PERS <PERSON_2>A\n5\" <" {
			t.Errorf("parts of %d: %q", size, text)
		}
	}
	if text := mask.Restore(`{"at":"<ADDRESS_1>"}`, true); text != `{"at":"A\n5\""}` {
		t.Errorf("in JSON: %s", text)
	}
}
