package auditpackage_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

const expected wire.Hash = "sha256:f846b415dcada6c698a492692509df1bf1933adea36529c8acf07facb3383036"

// The entry is that of the tests of k13-acceptor, in another order and with its place. The leaf was computed
// with neither of the two programs (Python: hashlib and json), so all three agree about it.
func TestTheLeafIsThatOfTheDesign(t *testing.T) {
	const text = `{"epoch": 1, "sequence": 7, "leaf": "` + expected + `", "version": 1, "type": "f.model",
		"source": "spiffe://test/k10", "run": "0193c1a2-0000-7000-8000-000000000000", "purpose": "answer",
		"time": "2026-12-14T16:01:02.345Z", "fields": {"tokens": 1.2e3, "model": "m-1"},
		"previous": "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}`
	entry, err := auditpackage.ParseEntry(jsontext.Value(text))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Content != expected || entry.Leaf != expected || entry.Previous != auditpackage.Nothing {
		t.Errorf("leaf %s, previous %s", entry.Content, entry.Previous)
	}
	if entry.Epoch != 1 || entry.Sequence != 7 || entry.Type != "f.model" || entry.Version != 1 {
		t.Errorf("entry %+v", entry)
	}
}

func TestATextWithTwoMeaningsIsNoEntry(t *testing.T) {
	const text = `{"type": "f.model", "fields": {"model": "m-1", "model": "m-2"}}`
	if entry, err := auditpackage.ParseEntry(jsontext.Value(text)); err == nil {
		t.Errorf("entry %+v", entry)
	}
}
