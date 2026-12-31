// What the tests check in a proof package: all that somebody can check who has nothing but the package and the
// public keys.

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// proven is a proof package that somebody has checked.
type proven struct {
	files map[string][]byte
	// manifest is the hash that the evidence chain has to have.
	manifest wire.Hash
	// entries are those in the evidence, e.g. "k17.request opened", and withheld are those without all of
	// their content.
	entries, withheld []string
}

// fetches returns the proof package of a request, or the code with which K17 refuses it.
func (s *stage) fetches(person wire.Pseudonym, id wire.ID) ([]byte, string) {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("audit"))
	defer cancel()
	answer, err := s.person(person).Call(ctx, "getProofPackage", at(id), nil)
	if err != nil {
		return nil, s.refused(err)
	}
	return answer.Body, ""
}

// ends waits until a request is complete, fetches its proof package and checks it.
func (s *stage) ends(person wire.Pseudonym, id wire.ID) proven {
	s.t.Helper()
	s.wait("the end of the request", func() bool { return s.sees(person, id).State == "complete" })
	archive, code := s.fetches(person, id)
	if code != "" {
		s.t.Fatalf("the proof package: %q", code)
	}
	made := proven{files: unpacked(s.t, archive)}
	made.manifest = s.signed(id, made.files)
	made.check(s.t)
	for name, text := range made.files {
		if strings.Contains(string(text), "Sample") {
			s.t.Errorf("%s has the words of the person", name)
		}
	}
	return made
}

// unpacked returns the files of a package.
func unpacked(t *testing.T, archive []byte) map[string][]byte {
	t.Helper()
	opened, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, each := range opened.File {
		content, err := each.Open()
		if err != nil {
			t.Fatal(err)
		}
		if files[each.Name], err = io.ReadAll(content); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// signed follows a package from its signature over the manifest to every file, and returns the hash of the
// manifest.
func (s *stage) signed(id wire.ID, files map[string][]byte) wire.Hash {
	s.t.Helper()
	set, err := jose.ParseSignatureSet(files["signature.json"])
	if err != nil {
		s.t.Fatal(err)
	}
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("audit"))
	defer cancel()
	service := keys.NewService(s.Client("k17", keys.Provider(s.Vault.Address), nil), servicetest.Catalogue(s.t, "k17"))
	published, err := service.KeySet(ctx, "k17.proof")
	if err != nil {
		s.t.Fatal(err)
	}
	text, err := set.Verify(nil, jose.KeysOf(published, "k17.proof"))
	if err != nil {
		s.t.Fatal(err)
	}
	wanted := fmt.Sprintf(`{"installation":"test","manifest":%q,"request":%q,"statement":"k17.proof"}`,
		wire.SHA256(files["manifest.json"]), id)
	if string(text) != wanted {
		s.t.Errorf("signed is %s instead of %s", text, wanted)
	}
	var manifest struct {
		Request wire.ID              `json:"request"`
		Files   map[string]wire.Hash `json:"files"`
	}
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil || manifest.Request != id {
		s.t.Errorf("manifest %s, %v", files["manifest.json"], err)
	}
	hashes := map[string]wire.Hash{}
	for name, text := range files {
		if name != "manifest.json" && name != "signature.json" {
			hashes[name] = wire.SHA256(text)
		}
	}
	if !maps.Equal(hashes, manifest.Files) {
		s.t.Errorf("the manifest names %v instead of %v", manifest.Files, hashes)
	}
	return wire.SHA256(files["manifest.json"])
}

// evidenceLine is a line of the evidence.
type evidenceLine struct {
	Package *struct {
		Contract string         `json:"contract"`
		Keys     jsontext.Value `json:"keys"`
	} `json:"package"`
	Checkpoint *struct {
		Note  string `json:"note"`
		Epoch uint64 `json:"epoch"`
	} `json:"checkpoint"`
	Entry     map[string]jsontext.Value `json:"entry"`
	Inclusion []wire.Hash               `json:"inclusion"`
	Withheld  bool                      `json:"withheld"`
	End       *struct {
		Entries int `json:"entries"`
	} `json:"end"`
}

// check checks the evidence of a package line by line: the checkpoint with the keys of the package, and
// every entry from its content to the root of the tree.
func (p *proven) check(t *testing.T) {
	t.Helper()
	var lines []evidenceLine
	for text := range strings.Lines(string(p.files["package.jsonl"])) {
		var line evidenceLine
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("%v in the line %s", err, text)
		}
		lines = append(lines, line)
	}
	if len(lines) < 3 || lines[0].Package == nil || lines[1].Checkpoint == nil {
		t.Fatalf("the evidence is %s", p.files["package.jsonl"])
	}
	about, last := lines[0].Package, lines[len(lines)-1]
	if about.Contract != "k13.audit-package.v1" || last.End == nil || last.End.Entries != len(lines)-3 {
		t.Errorf("the evidence is %s", p.files["package.jsonl"])
	}
	by, err := jose.ParseKeySet(about.Keys)
	if err != nil {
		t.Fatal(err)
	}
	origin := checkpoint.Origin("test", lines[1].Checkpoint.Epoch)
	root, err := checkpoint.Open([]byte(lines[1].Checkpoint.Note), origin, by.All()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines[2 : len(lines)-1] {
		p.add(t, root, line)
	}
}

// add checks an entry against the root of the tree and notes what it is about.
func (p *proven) add(t *testing.T, root checkpoint.Checkpoint, line evidenceLine) {
	t.Helper()
	var said struct {
		Sequence uint64    `json:"sequence"`
		Leaf     wire.Hash `json:"leaf"`
		Type     string    `json:"type"`
		Fields   struct {
			Change string `json:"change"`
		} `json:"fields"`
	}
	text, errText := json.Marshal(line.Entry)
	if err := json.Unmarshal(text, &said); err != nil || errText != nil {
		t.Fatal(err, errText)
	}
	if err := root.Includes(said.Sequence, said.Leaf, line.Inclusion); err != nil {
		t.Errorf("entry %d: %v", said.Sequence, err)
	}
	name := strings.TrimSpace(said.Type + " " + said.Fields.Change)
	p.entries = append(p.entries, name)
	for _, place := range []string{"epoch", "sequence", "leaf"} {
		delete(line.Entry, place)
	}
	content, err := wire.Canonical(line.Entry)
	if err != nil {
		t.Fatal(err)
	}
	if leaf := wire.SHA256(append([]byte{0}, content...)); line.Withheld {
		p.withheld = append(p.withheld, name)
	} else if leaf != said.Leaf {
		t.Errorf("the content of entry %d leads to another leaf", said.Sequence)
	}
}
