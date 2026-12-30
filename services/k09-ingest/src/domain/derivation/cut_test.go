// Tests of the cutting: where passages end, and that their ranges lead to their text.

package derivation_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

// cut divides blocks and checks what holds for every passage.
func cut(t *testing.T, blocks ...derivation.Block) []knowledge.Passage {
	t.Helper()
	text := derivation.Text{Blocks: blocks, Complete: true}
	of := knowledge.Input{Object: wire.NewID(), Revision: 2}
	passages, err := text.Cut(of, "en")
	if err != nil || !text.Complete {
		t.Fatalf("complete %t, %v", text.Complete, err)
	}
	var texts []string
	for _, block := range blocks {
		texts = append(texts, block.Text)
	}
	whole := []rune(strings.Join(texts, "\n"))
	for index, passage := range passages {
		if passage.Object != of.Object || passage.Revision != 2 || passage.Position != index ||
			passage.Language != "en" || passage.ID == "" {
			t.Errorf("passage %d is %+v", index, passage)
		}
		if found := string(whole[passage.Start:passage.End]); found != passage.Text {
			t.Errorf("passage %d has the text %q, but %q is at its place", index, passage.Text, found)
		}
		if size := passage.End - passage.Start; size > 1200 {
			t.Errorf("passage %d has %d characters", index, size)
		}
	}
	return passages
}

// texts returns the texts of passages with their paths and pages.
func texts(passages []knowledge.Passage) (found []string) {
	for _, passage := range passages {
		found = append(found, fmt.Sprintf("%s|%d|%s", passage.Path, passage.Page, passage.Text))
	}
	return found
}

func TestPassagesEndWithTheirSection(t *testing.T) {
	found := texts(cut(t,
		derivation.Block{Text: "Travel", Heading: 1},
		derivation.Block{Text: "Trains", Heading: 2},
		derivation.Block{Text: "Book früh."},
		derivation.Block{Text: "Second class."},
		derivation.Block{Text: "Planes", Heading: 2},
		derivation.Block{Text: "Never.", Page: 0},
		derivation.Block{Text: "Money", Heading: 1},
		derivation.Block{Text: "Later.", Page: 1},
		derivation.Block{Text: "Page two.", Page: 2},
		derivation.Block{Text: "A picture", Heading: 3, Part: "a.docx"},
		derivation.Block{Text: "Of a train.", Part: "a.docx"},
		derivation.Block{Text: "Notes", Part: "b.txt"},
	))
	expected := []string{
		"Travel / Trains|0|Travel\nTrains\nBook früh.\nSecond class.",
		"Travel / Planes|0|Planes\nNever.",
		"Money|0|Money",
		"Money|1|Later.",
		"Money|2|Page two.",
		"a.docx / A picture|0|A picture\nOf a train.",
		"b.txt|0|Notes",
	}
	if !slices.Equal(found, expected) {
		t.Errorf("passages:\n%s", strings.Join(found, "\n"))
	}
	if found := cut(t); len(found) != 0 {
		t.Errorf("no text has %+v", found)
	}
}

func TestLongTextsAreDividedWhereItHurtsLeast(t *testing.T) {
	line, sentence := strings.Repeat("a", 899), strings.Repeat("ß", 698)+". "
	for name, wanted := range map[string]struct {
		text string
		ends []int
	}{
		"line":            {line + "\n" + strings.Repeat("b. ", 300) + "b", []int{899, 1801}},
		"sentence":        {sentence + strings.Repeat("word ", 200) + "end", []int{699, 1703}},
		"word":            {strings.Repeat("word ", 300) + "end", []int{1199, 1503}},
		"nothing to find": {strings.Repeat("字", 2500), []int{1200, 2400, 2500}},
	} {
		var ends []int
		for _, passage := range cut(t, derivation.Block{Text: wanted.text}) {
			ends = append(ends, passage.End)
		}
		if !slices.Equal(ends, wanted.ends) {
			t.Errorf("%s: passages end at %v, expected %v", name, ends, wanted.ends)
		}
	}
}

func TestParagraphsShareAPassageWhileTheyFit(t *testing.T) {
	paragraph := derivation.Block{Text: strings.Repeat("x", 500)}
	if found := cut(t, paragraph, paragraph, paragraph); len(found) != 2 || found[0].End != 1001 {
		t.Errorf("passages %+v", found)
	}
	long := derivation.Block{Text: strings.Repeat("word ", 300) + "end"}
	heading := derivation.Block{Text: "Rules", Heading: 1}
	if found := cut(t, heading, long); len(found) != 2 || !strings.HasPrefix(found[0].Text, "Rules\nword") {
		t.Errorf("a heading is alone: %q", texts(found))
	}
	heading.Text = strings.Repeat("Rules ", 150) + "end"
	if found := cut(t, heading, long); len(found) != 3 || len([]rune(found[1].Path)) != 300 {
		t.Errorf("a long heading: %q", texts(found))
	}
}

func TestATextWithTooManyPassagesIsIncomplete(t *testing.T) {
	text := derivation.Text{Complete: true}
	for page := range 20_002 {
		text.Blocks = append(text.Blocks, derivation.Block{Text: "x", Page: page + 1})
	}
	passages, err := text.Cut(knowledge.Input{Object: wire.NewID(), Revision: 1}, "")
	if err != nil || len(passages) != 20_000 || text.Complete {
		t.Errorf("%d passages, complete %t, %v", len(passages), text.Complete, err)
	}
	if _, err := text.Cut(knowledge.Input{Object: "none"}, ""); err == nil {
		t.Error("a text without an object has passages")
	}
}
