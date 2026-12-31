// An installation that exists only in a test, and the packages it gives away. Its tree is that of the module
// of the standard, not the one of K13, and its keys and time stamps come from the helpers of go-checkpoint.

package main

import (
	"encoding/hex"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const installation = "example"

// object is a JSON object that a test can change.
type object = map[string]any

// sample is the installation.
type sample struct {
	t         *testing.T
	signer    *checkpointtest.Signer
	authority *timestamptest.Authority
	epochs    []*history
	selection object
	// now is the time of its last entry. The next time stamp says the same.
	now time.Time
}

// history is an epoch: its entries, the tree over them and the checkpoints that were signed.
type history struct {
	of     *sample
	number uint64
	// after is how many days after the first epoch it begins.
	after   int
	tree    *testonly.Tree
	entries []object
	signed  []object
	// proven is the size of the last checkpoint that a restore has not lost.
	proven uint64
}

// newSample returns an installation with one epoch: 20 entries, and checkpoints over 8, 15 and all of them, of
// which the first two have a time stamp.
func newSample(t *testing.T) *sample {
	t.Helper()
	made := &sample{
		t: t, signer: checkpointtest.New(t, "1"), authority: timestamptest.New(t), selection: object{},
	}
	made.authority.Change(timestamptest.Changes{Clock: func() time.Time { return made.now }})
	first := made.epoch()
	first.grow(8)
	first.sign(true)
	first.grow(7)
	first.sign(true)
	first.grow(5)
	first.sign(false)
	return made
}

// epoch begins an epoch, one day after the one before.
func (s *sample) epoch() *history {
	made := &history{
		of: s, number: uint64(len(s.epochs)) + 1, after: len(s.epochs), tree: testonly.New(rfc6962.DefaultHasher),
	}
	s.epochs = append(s.epochs, made)
	return made
}

// grow adds questions to the chain.
func (h *history) grow(count int) {
	for range count {
		h.add("f.question", "k05", object{"channel": "web", "data_class": "internal"})
	}
}

// add adds an entry, as k13-acceptor would write it.
func (h *history) add(name, writer string, fields object) object {
	return h.change(name, writer, fields, nil)
}

// change adds an entry that differs from what k13-acceptor would write, as if K13 itself had done it.
func (h *history) change(name, writer string, fields object, different object) object {
	h.of.t.Helper()
	h.of.now = time.Date(2026, 12, 14+h.after, 16, 0, len(h.entries), 0, time.UTC)
	previous := any(hash(rfc6962.DefaultHasher.EmptyRoot()))
	if count := len(h.entries); count > 0 {
		previous = h.entries[count-1]["leaf"]
	}
	versions := map[string]int{"system.restore": 3, "k13.timestamp": 2}
	entry := object{
		"type": name, "version": max(1, versions[name]), "time": wire.At(h.of.now).String(),
		"source": "spiffe://" + installation + "/" + writer, "purpose": "answer",
		"run": "0193c1a2-0000-7000-8000-000000000000", "fields": fields, "previous": previous,
	}
	maps.Copy(entry, different)
	content := canonical(h.of.t, entry)
	h.tree.AppendData(content)
	entry["epoch"], entry["sequence"] = h.number, len(h.entries)
	entry["leaf"] = hash(rfc6962.DefaultHasher.HashLeaf(content))
	h.entries = append(h.entries, entry)
	return entry
}

// sign signs the tree as it is.
func (h *history) sign(stamped bool) {
	h.of.t.Helper()
	size := h.tree.Size()
	line := h.of.signed(h.number, size, h.tree.HashAt(size), stamped)
	if h.proven > 0 {
		proof, err := h.tree.ConsistencyProof(h.proven, size)
		if err != nil {
			h.of.t.Fatal(err)
		}
		line["consistency"] = hashes(proof)
	}
	h.signed, h.proven = append(h.signed, line), size
}

// signed returns the line with a checkpoint.
func (s *sample) signed(epoch, size uint64, root []byte, stamped bool) object {
	s.t.Helper()
	note := s.signer.Note(s.t, checkpoint.Checkpoint{
		Origin: checkpoint.Origin(installation, epoch), Size: size, Root: wire.Hash(hash(root)),
	})
	given := object{
		"note": string(note), "epoch": epoch, "size": size, "root": hash(root),
		"created": "2026-12-14T17:00:00.000Z",
	}
	if stamped {
		given["timestamp_token"], given["timestamp_provider"] = s.stampOf(note), "tsa.example.org"
	}
	return object{"checkpoint": given}
}

// stampOf returns a time stamp over a note.
func (s *sample) stampOf(note []byte) []byte {
	s.t.Helper()
	query, err := timestamp.NewQuery(note)
	if err != nil {
		s.t.Fatal(err)
	}
	question, err := query.Question()
	if err != nil {
		s.t.Fatal(err)
	}
	answer, err := s.authority.Answer(question)
	if err != nil {
		s.t.Fatal(err)
	}
	trusted, err := timestamp.ParseAuthorities(s.authority.Trusted)
	if err != nil {
		s.t.Fatal(err)
	}
	stamp, err := query.Read(answer, trusted)
	if err != nil {
		s.t.Fatal(err)
	}
	return stamp.Token
}

// lines returns the package with everything.
func (s *sample) lines() []object {
	s.t.Helper()
	keys := checkpointtest.Publish(s.t, s.signer.Keys...)
	lines := []object{{"package": object{
		"contract": "k13.audit-package.v1", "id": "0193c1a2-0000-7000-8000-0000000000aa", "installation": installation,
		"created": "2026-12-14T18:00:00.000Z", "selection": s.selection, "keys": keys,
	}}}
	checkpoints, entries := 0, 0
	for _, epoch := range s.epochs {
		lines = append(lines, epoch.signed...)
		for sequence, entry := range epoch.entries {
			line := object{"entry": entry}
			line["inclusion"] = epoch.inclusion(uint64(sequence))
			lines = append(lines, line)
		}
		checkpoints, entries = checkpoints+len(epoch.signed), entries+len(epoch.entries)
	}
	return append(lines, object{"end": object{"checkpoints": checkpoints, "entries": entries}})
}

// inclusion returns the proof for an entry, or an empty one if no checkpoint covers it.
func (h *history) inclusion(sequence uint64) []string {
	h.of.t.Helper()
	if sequence >= h.proven {
		return []string{}
	}
	proof, err := h.tree.InclusionProof(sequence, h.proven)
	if err != nil {
		h.of.t.Fatal(err)
	}
	return hashes(proof)
}

// canonical returns the form in which K13 stores an entry, made by the library that K13 uses.
func canonical(t *testing.T, entry object) []byte {
	t.Helper()
	content, err := wire.Canonical(entry)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// plain returns lines as somebody reads them who has only the package. Changes to them do not reach the sample.
func plain(t *testing.T, lines []object) []object {
	t.Helper()
	var read []object
	text, err := json.Marshal(lines)
	if err == nil {
		err = json.Unmarshal(text, &read)
	}
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// written writes lines into a file and returns its path.
func written(t *testing.T, lines []object) string {
	t.Helper()
	return file(t, "package.jsonl", []byte(text(t, lines)))
}

// text returns lines as they stand in the file of a package.
func text(t *testing.T, lines []object) string {
	t.Helper()
	var made strings.Builder
	for _, line := range lines {
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		made.Write(encoded)
		made.WriteString("\n")
	}
	return made.String()
}

// file writes a file and returns its path.
func file(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// trust returns the options with everything a reader can know from somewhere else.
func (s *sample) trust() []string {
	s.t.Helper()
	keys, err := json.Marshal(checkpointtest.Publish(s.t, s.signer.Keys...))
	if err != nil {
		s.t.Fatal(err)
	}
	return []string{
		"-keys", file(s.t, "keys.json", keys), "-authorities", file(s.t, "authorities.pem", s.authority.Trusted),
	}
}

// hash writes a hash as the contracts do.
func hash(value []byte) string {
	return "sha256:" + hex.EncodeToString(value)
}

// hashes writes the hashes of a proof.
func hashes(proof [][]byte) []string {
	texts := make([]string, len(proof))
	for index, value := range proof {
		texts[index] = hash(value)
	}
	return texts
}
