// Tests of the IDs of passages.

package knowledge_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// identified returns the ID of a passage after a change, and checks its form.
func identified(t *testing.T, passage knowledge.Passage, change func(passage *knowledge.Passage)) wire.ID {
	t.Helper()
	change(&passage)
	made, err := passage.Identified()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wire.ParseID(string(made.ID)); err != nil || !made.ID.Time().Equal(passage.Object.Time()) {
		t.Errorf("ID %s for the object %s: %v", made.ID, passage.Object, err)
	}
	return made.ID
}

func TestAPassageKeepsItsID(t *testing.T) {
	first := knowledge.Passage{Object: wire.NewID(), Revision: 1, Start: 5, End: 9, Path: "Rules", Text: "free"}
	wanted := identified(t, first, func(*knowledge.Passage) {})
	again := identified(t, first, func(p *knowledge.Passage) { p.Position, p.Page, p.Language = 7, 2, "en" })
	if again != wanted {
		t.Errorf("the same text has the IDs %s and %s", wanted, again)
	}
	other := wire.NewID()
	for name, change := range map[string]func(p *knowledge.Passage){
		"object":   func(p *knowledge.Passage) { p.Object = other },
		"revision": func(p *knowledge.Passage) { p.Revision = 2 },
		"range":    func(p *knowledge.Passage) { p.Start = 4 },
		"text":     func(p *knowledge.Passage) { p.Text = "fred" },
		"path":     func(p *knowledge.Passage) { p.Path = "" },
	} {
		if identified(t, first, change) == wanted {
			t.Errorf("another %s does not change the ID", name)
		}
	}
	if _, err := (knowledge.Passage{Object: "none"}).Identified(); err == nil {
		t.Error("a passage without an object has an ID")
	}
}
