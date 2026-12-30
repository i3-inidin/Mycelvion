// Entries that say something about people, from the writer to the files.

package main

import (
	"bytes"
	"context"
	"io/fs"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// approval is an entry of K11 about the person who approved something.
func approval(key, approver string) evidence.Entry {
	return evidence.Entry{
		Type: "h.approval", Key: key, Fields: map[string]any{"result": "confirmed"},
		Persons: []evidence.Person{{Pseudonym: person, Fields: map[string]any{"approver": approver}}},
	}
}

func TestWhatIsSaidAboutPeopleStaysWithTheirKeys(t *testing.T) {
	const name = "Erika Mustermann"
	unit, claims := start(t), callctx.Token{Subject: person, Area: "sales"}
	call := callctx.NewCall("approval")
	call.Token = &claims
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	writer := unit.writer("k11", unit.kernel.Issuer.Session(claims))
	first, err := writer.Write(ctx, approval("a", name))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := writer.Write(ctx, approval("a", name)); err != nil || again != first {
		t.Errorf("the same again: %v, %v", again, err)
	}
	if _, err := writer.Write(ctx, approval("a", "Max Mustermann")); codeOf(err) != "k13.conflict.idempotency" {
		t.Errorf("another name under the same key: %v", err)
	}

	unit.kernel.Vault.Fail("halted.provider")
	if _, err := writer.Write(ctx, approval("b", name)); codeOf(err) != "k13.halted.keys" {
		t.Errorf("without K18: %v", err)
	}
	other := approval("c", name)
	other.Persons = nil
	if _, err := writer.Write(ctx, other); err != nil {
		t.Errorf("an entry about nobody without K18: %v", err)
	}
	unit.kernel.Vault.Fail("")
	unit.shows(call.Run, first, 2)

	unit.end()
	stored := unit.entries()
	chained(t, stored, 2)
	if len(stored[0].PersonalParts) != 1 || stored[0].PersonalParts[0].Person() != person {
		t.Errorf("personal parts %+v", stored[0].PersonalParts)
	}
	unit.hides(name)
}

// shows checks that the writer finds its entries of a run without personal parts.
func (a *acceptor) shows(run wire.ID, first wire.EvidenceRef, count int) {
	a.t.Helper()
	var page struct {
		Entries []struct {
			Leaf  wire.Hash `json:"leaf"`
			Parts []any     `json:"personal_parts"`
		} `json:"entries"`
	}
	call := callctx.NewCall("approval")
	call.Run = run
	ctx, cancel := callctx.With(context.WithoutCancel(a.t.Context()), call)
	defer cancel()
	input := client.Input{Query: map[string][]string{"run": {string(run)}}}
	if _, err := a.client("k11", nil).Call(ctx, "searchEntries", input, &page); err != nil {
		a.t.Fatal(err)
	}
	if len(page.Entries) != count || page.Entries[0].Leaf != first.Hash || page.Entries[0].Parts != nil {
		a.t.Errorf("found %+v", page.Entries)
	}
}

// hides checks that no file of the log has a text.
func (a *acceptor) hides(text string) {
	a.t.Helper()
	files := a.volume().FS()
	err := fs.WalkDir(files, ".", func(path string, found fs.DirEntry, err error) error {
		if err != nil || found.IsDir() {
			return err
		}
		content, err := fs.ReadFile(files, path)
		if bytes.Contains(content, []byte(text)) {
			a.t.Errorf("%s has the text in plaintext", path)
		}
		return err
	})
	if err != nil {
		a.t.Fatal(err)
	}
}
