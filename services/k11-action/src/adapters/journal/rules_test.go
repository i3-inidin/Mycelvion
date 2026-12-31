package journal_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Rule implements journal.Notes.
func (n notes) Rule(_ context.Context, _ pgx.Tx, id string, version int, entry wire.EvidenceRef) error {
	n.enacted <- fmt.Sprintf("%s@%d", id, version)
	return isPlace(entry)
}

func TestARuleThatComesIntoForceIsProven(t *testing.T) {
	made := start(t)
	adopted := rulebook.Document{
		Content: rulebook.Content{ID: "default.lunch", Tier: rulebook.TierDefault}, Version: 2,
		Hash: wire.SHA256([]byte("lunch")), State: rulebook.Active,
	}
	err := made.database.Write(t.Context(), func(tx pgx.Tx) error { return made.Adopted(t.Context(), tx, adopted) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case name := <-made.notes.enacted:
		if name != "default.lunch@2" {
			t.Errorf("the entry is kept with %s", name)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing is proven")
	}
	_, entries := made.chain.tried()
	said := fmt.Sprintf(`k11.rule-document {"change":"active","document_hash":%q,"rule":"default.lunch",`+
		`"tier":"default","version":2}`, adopted.Hash)
	if len(entries) != 1 || !strings.HasPrefix(entries[0], "system.rulebook ") || !strings.HasSuffix(entries[0], said) {
		t.Errorf("%q instead of %s", entries, said)
	}
}
