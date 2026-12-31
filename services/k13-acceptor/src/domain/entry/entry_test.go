package entry_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// example returns an entry as a component would cause it.
func example(t *testing.T) entry.Entry {
	t.Helper()
	at, err := wire.ParseTimestamp("2026-12-14T16:01:02.345Z")
	if err != nil {
		t.Fatal(err)
	}
	return entry.Entry{
		Type: "f.model", Version: 1, Time: at, Source: "spiffe://test/k10",
		Run: "0193c1a2-0000-7000-8000-000000000000", Purpose: "answer",
		Fields: jsontext.Value(`{"tokens": 1200, "model": "m-1"}`), Previous: entry.Empty,
	}
}

func TestTheCanonicalFormIsSortedAndWithoutPlace(t *testing.T) {
	content, err := example(t).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"fields":{"model":"m-1","tokens":1200},` +
		`"previous":"sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",` +
		`"purpose":"answer","run":"0193c1a2-0000-7000-8000-000000000000","source":"spiffe://test/k10",` +
		`"time":"2026-12-14T16:01:02.345Z","type":"f.model","version":1}`
	if string(content) != expected {
		t.Errorf("canonical form\n%s\nexpected\n%s", content, expected)
	}
}

func TestTheLeafIsTheOneOfTheStandard(t *testing.T) {
	content, err := example(t).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	// RFC 9162, 2.1.1: a zero byte in front, so that no inner node can be passed off as a leaf.
	sum := sha256.Sum256(append([]byte{0}, content...))
	if leaf := entry.Leaf(content); leaf != wire.Hash("sha256:"+hex.EncodeToString(sum[:])) {
		t.Errorf("leaf %s", leaf)
	}
}

func TestAParsedEntryHasTheSameCanonicalForm(t *testing.T) {
	first := example(t)
	first.Area, first.Principal = "sales", "p-00000000000000000000000001"
	content, err := first.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := entry.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	again, err := parsed.Canonical()
	if err != nil || string(again) != string(content) {
		t.Errorf("%s, %v", again, err)
	}
}

func TestAnEntryHasALimit(t *testing.T) {
	large := example(t)
	large.Fields = jsontext.Value(`{"rules":"` + strings.Repeat("x", entry.MaxSize) + `"}`)
	if _, err := large.Canonical(); !errors.Is(err, entry.ErrTooLarge) {
		t.Errorf("error %v", err)
	}
}
