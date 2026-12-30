// Tests of the rules for items.

package knowledge_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	one   = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	other = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
)

// hashed returns the hash of rights.
func hashed(t *testing.T, rights knowledge.Rights) wire.Hash {
	t.Helper()
	found, err := rights.Hash()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestRightsAreTheSameInAnyOrder(t *testing.T) {
	rights := knowledge.NewRights([]string{"b", "a", "b"}, []wire.Pseudonym{other, one, other}, one)
	if !slices.Equal(rights.Groups, []string{"a", "b"}) || !slices.Equal(rights.Persons, []wire.Pseudonym{one, other}) {
		t.Errorf("rights %+v", rights)
	}
	same := knowledge.NewRights([]string{"a", "b"}, []wire.Pseudonym{one, other}, one)
	same.Version = 7
	if hashed(t, rights) != hashed(t, same) {
		t.Error("the order or the version makes a difference")
	}
	for name, different := range map[string]knowledge.Rights{
		"a group less":  knowledge.NewRights([]string{"a"}, []wire.Pseudonym{one, other}, one),
		"a person less": knowledge.NewRights([]string{"a", "b"}, []wire.Pseudonym{one}, one),
		"no owner":      knowledge.NewRights([]string{"a", "b"}, []wire.Pseudonym{one, other}, ""),
	} {
		if hashed(t, rights) == hashed(t, different) {
			t.Errorf("%s makes no difference", name)
		}
	}
	nobody, stale := knowledge.NewRights(nil, nil, ""), knowledge.NewRights(nil, nil, "")
	stale.Stale = true
	if hashed(t, nobody) == hashed(t, stale) {
		t.Error("rights without readers look like rights nobody has read yet")
	}
}

func TestADescriptionHasAHash(t *testing.T) {
	first, err := knowledge.Description{Title: "Travel rules"}.Hash()
	if err != nil {
		t.Fatal(err)
	}
	second, err := knowledge.Description{Link: "Travel rules"}.Hash()
	if err != nil || first == second {
		t.Errorf("a link looks like a title: %v", err)
	}
}
