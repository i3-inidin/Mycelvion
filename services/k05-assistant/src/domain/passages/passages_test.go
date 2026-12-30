package passages_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
)

// list returns passages with these IDs, each with ten characters.
func list(ids ...wire.ID) []passages.Passage {
	made := make([]passages.Passage, len(ids))
	for index, id := range ids {
		made[index] = passages.Passage{ID: id, Text: strings.Repeat("õ", 10)}
	}
	return made
}

// ids returns the IDs of passages.
func ids(list []passages.Passage) string {
	var text strings.Builder
	for _, each := range list {
		text.WriteString(string(each.ID))
	}
	return text.String()
}

func TestListsAreMergedByTheirPlaces(t *testing.T) {
	merged := passages.Merge(list("a", "b", "c"), nil, list("d", "b"), list("e", "c"))
	if order := ids(merged); order != "bcade" {
		t.Errorf("the order is %s", order)
	}
}

func TestTheBestPassagesFitIntoAnOrder(t *testing.T) {
	all := list("a", "b", "c", "d", "e")
	all[1].Text = strings.Repeat("x", 25)
	for _, each := range []struct {
		most, characters int
		chosen           string
	}{{5, 100, "abcde"}, {2, 100, "ab"}, {5, 30, "acd"}, {5, 5, ""}} {
		if chosen := ids(passages.Best(all, each.most, each.characters)); chosen != each.chosen {
			t.Errorf("%d passages of %d characters are %q", each.most, each.characters, chosen)
		}
	}
}

func TestACitationShowsTheBeginningOfThePassage(t *testing.T) {
	passage := passages.Passage{ID: "p", Original: "o", Title: "Travel policy", Text: strings.Repeat("ä", 1001)}
	citation := passage.Citation()
	if length := len([]rune(citation.Quote)); length != 1000 || !strings.HasSuffix(citation.Quote, "ä…") {
		t.Errorf("the quote has %d characters", length)
	}
	if citation.Passage != "p" || citation.Original != "o" || citation.Title != "Travel policy" {
		t.Errorf("the citation is %+v", citation)
	}
	passage.Text = "Short."
	if quote := passage.Citation().Quote; quote != "Short." {
		t.Errorf("the quote is %q", quote)
	}
}
