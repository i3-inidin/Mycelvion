// What an installation can do that has all its keys and writes what it wants, and what stands against it.

package main

import (
	"strings"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"
)

func TestAnInstallationThatChangesItsPastIsFound(t *testing.T) {
	s := newSample(t)
	first := s.epochs[0]
	path := written(t, s.lines())
	early := file(t, "early.txt", []byte(checkpointIn(s.lines(), 1)["note"].(string)))
	checked(t, valid, "\nVALID.", append(s.trust(), "-checkpoint", early, path)...)

	t.Run("in a new history", func(t *testing.T) {
		other := *s
		other.epochs = nil
		again := other.epoch()
		again.grow(4)
		again.add("f.question", "k05", object{"channel": "mcp"})
		again.grow(3)
		again.sign(true)
		path := written(t, other.lines())
		checked(t, valid, "\nVALID.", append(s.trust(), path)...)
		checked(t, notValid, "The installation has signed two histories",
			append(s.trust(), "-checkpoint", early, path)...)
	})
	t.Run("between two checkpoints", func(t *testing.T) {
		other := *s
		again := &history{of: &other, number: 1, tree: testonly.New(rfc6962.DefaultHasher)}
		other.epochs = []*history{again}
		again.grow(8)
		again.sign(false)
		again.tree, again.entries = testonly.New(rfc6962.DefaultHasher), nil
		again.add("f.question", "k05", object{"channel": "mcp"})
		again.grow(11)
		again.sign(false)
		checked(t, notValid, "something before it was changed or removed. It does not contain checkpoint 8",
			append(s.trust(), written(t, other.lines()))...)
	})
	t.Run("by leaving out the end", func(t *testing.T) {
		late := file(t, "late.txt", []byte(checkpointIn(s.lines(), 3)["note"].(string)))
		other := *s
		other.epochs = []*history{{
			of: &other, number: 1, tree: first.tree, entries: first.entries[:15], signed: first.signed[:2], proven: 15,
		}}
		path := written(t, other.lines())
		checked(t, valid, "\nVALID.", append(s.trust(), path)...)
		checked(t, notValid, "Entries were cut off", append(s.trust(), "-checkpoint", late, path)...)
	})
	t.Run("with entries that it never signed", func(t *testing.T) {
		other := newSample(t)
		other.epochs[0].grow(130)
		report := checked(t, notValid, "epoch 1, entry 20: it is not in the tree of checkpoint 20",
			append(other.trust(), written(t, other.lines()))...)
		if !strings.Contains(report, "\n  - and 30 more\n") {
			t.Errorf("the report does not end the list of faults:\n%s", report)
		}
	})
	t.Run("with other keys", func(t *testing.T) {
		forged := newSample(t)
		path := written(t, forged.lines())
		checked(t, notValid, "is not among the keys you have named", append(s.trust(), path)...)
		checked(t, notValid, "early.txt: checkpoint is not valid", "-checkpoint", early, path)
	})
	t.Run("in another installation", func(t *testing.T) {
		lines := plain(t, s.lines())
		lines[0]["package"].(object)["installation"] = "other"
		checked(t, notValid, "of another installation", append(s.trust(), "-checkpoint", early, written(t, lines))...)
	})
}

// The proofs of these entries hold, because K13 itself has written them. What the design says about entries does
// not.
func TestWhatK13ShouldNotHaveWrittenIsFound(t *testing.T) {
	const nobody = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	for name, each := range map[string]struct {
		grow     func(h *history)
		expected int
		sentence string
	}{
		"an entry names another one before it": {func(h *history) {
			h.change("f.question", "k05", object{}, object{"previous": nobody})
		}, notValid, "epoch 1, entry 20: it does not name the entry that stands before it"},
		"a field that is not in the catalogue": {func(h *history) {
			h.add("f.question", "k05", object{"channel": "web", "name": "somebody"})
		}, notValid, "epoch 1, entry 20: fields of f.question: does not match the contract"},
		"a value that is not in the catalogue": {func(h *history) {
			h.add("f.question", "k05", object{"channel": "letter"})
		}, notValid, "epoch 1, entry 20: fields of f.question: does not match the contract at /channel"},
		"a writer that may not": {func(h *history) {
			h.add("f.question", "k10", object{})
		}, notValid, "spiffe://example/k10 may not write f.question"},
		"a writer from somewhere else": {func(h *history) {
			h.change("f.question", "k05", object{}, object{"source": "spiffe://other/k05"})
		}, notValid, "spiffe://other/k05 may not write f.question"},
		"a unit of a component that may": {func(h *history) {
			h.add("k13.timestamp", "k13-checkpoint", object{"epoch": 1, "size": 15, "provider": "tsa.example.org"})
		}, valid, "\nVALID."},
		"a unit that an exact type does not name": {func(h *history) {
			h.add("w.deletion", "k09-connector-files", object{})
		}, notValid, "spiffe://example/k09-connector-files may not write w.deletion"},
		"a unit that an exact type names": {func(h *history) {
			h.add("w.deletion", "k09-ingest", object{})
		}, valid, "\nVALID."},
		"a type that is newer than this program": {func(h *history) {
			h.add("k05.new", "k05", object{})
		}, incomplete, "1 entries have only the fields they may have. This program does not know their types"},
		"a restore in a newer version": {func(h *history) {
			h.change("system.restore", "k13", object{"epoch": "one"}, object{"version": 99})
		}, incomplete, "epoch 1, entry 20: what this system.restore says, and whether it may stand there. " +
			"This program does not know version 99 of it"},
		"a gap in a newer version": {func(h *history) {
			h.change("system.timestamp.gap", "k13-checkpoint", object{"from": 1}, object{"version": 99})
		}, incomplete, "epoch 1, entry 20: when there were no time stamps. " +
			"This program does not know version 99 of system.timestamp.gap"},
		"a restore in the middle": {func(h *history) {
			h.add("system.restore", "k13", object{"epoch": 1})
		}, notValid, "epoch 1, entry 20: an epoch after the first one begins with a system.restore"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSample(t)
			each.grow(s.epochs[0])
			s.epochs[0].sign(true)
			checked(t, each.expected, each.sentence, append(s.trust(), written(t, s.lines()))...)
		})
	}
}
