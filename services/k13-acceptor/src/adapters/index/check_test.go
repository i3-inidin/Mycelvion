package index

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// change does to the tables what somebody with the rights of the unit could do.
func change(t *testing.T, of *Index, statement string) {
	t.Helper()
	err := of.store.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), statement)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestARowThatSaysSomethingElseIsFound(t *testing.T) {
	index, entries := open(t, 1), placed(0, "a", "b", "c")
	entries[1].Entry.Area, entries[1].Entry.Principal = "sales", "p-00000000000000000000000001"
	for name, statement := range map[string]string{
		"leaf":        "UPDATE entries SET leaf = sha256('x') WHERE sequence = 1",
		"time":        "UPDATE entries SET accepted = accepted + interval '1 millisecond' WHERE sequence = 1",
		"type":        "UPDATE entries SET type = 'f.answer' WHERE sequence = 1",
		"source":      "UPDATE entries SET source = 'spiffe://test/k09' WHERE sequence = 1",
		"other area":  "UPDATE entries SET area = 'legal' WHERE sequence = 1",
		"no area":     "UPDATE entries SET area = NULL WHERE sequence = 1",
		"run":         "UPDATE entries SET run = '0193c1a2-0000-7000-8000-000000000001' WHERE sequence = 1",
		"person":      "UPDATE entries SET principal = 'p-00000000000000000000000002' WHERE sequence = 1",
		"missing row": "DELETE FROM entries WHERE sequence = 1",
	} {
		change(t, index, "DELETE FROM entries")
		if err := index.Restore(t.Context(), entries); err != nil {
			t.Fatal(err)
		}
		if at, differs, err := index.Differs(t.Context(), entries); differs || err != nil {
			t.Fatalf("%s: entry %d differs before the change, %v", name, at, err)
		}
		change(t, index, statement)
		if at, differs, err := index.Differs(t.Context(), entries); at != 1 || !differs || err != nil {
			t.Errorf("%s: %d, %v, %v", name, at, differs, err)
		}
	}
}

// The log can fill an index that ends too early, so that is no contradiction.
func TestAnIndexThatEndsTooEarlyLacksEntries(t *testing.T) {
	index, entries := open(t, 1), placed(0, "a", "b", "c")
	for _, kept := range []int{0, 1, 2} {
		change(t, index, "DELETE FROM entries")
		if err := index.Restore(t.Context(), entries[:kept]); err != nil {
			t.Fatal(err)
		}
		if at, differs, err := index.Differs(t.Context(), entries); !errors.Is(err, chain.ErrIncomplete) {
			t.Errorf("with %d rows: %d, %v, %v", kept, at, differs, err)
		}
	}
}

func TestWhatWasFoundWrongIsRemembered(t *testing.T) {
	index := open(t, 1)
	next := &Index{index.store, 2}
	if at, err := index.Remembered(t.Context()); at != nil || err != nil {
		t.Errorf("%+v, %v although nothing was found", at, err)
	}
	for _, at := range []chain.Spot{{Kind: "entries", First: 256, Second: 256}, {Kind: "root", First: 7}} {
		if err := index.Remember(t.Context(), &at); err != nil {
			t.Fatal(err)
		}
		if found, err := index.Remembered(t.Context()); err != nil || found == nil || *found != at {
			t.Errorf("%+v, %v", found, err)
		}
		if found, err := next.Remembered(t.Context()); found != nil || err != nil {
			t.Errorf("%+v, %v in another epoch", found, err)
		}
	}
	if err := index.Remember(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if at, err := index.Remembered(t.Context()); at != nil || err != nil {
		t.Errorf("%+v, %v after it was right again", at, err)
	}
}
