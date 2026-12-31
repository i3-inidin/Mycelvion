// The files of a proof package and how they are packed (K17 LLD 3.4).

package proof

import (
	"archive/zip"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// evidenceContract is the form of the lines with the evidence. The verifier of K13 checks them.
const evidenceContract = "k13.audit-package.v1"

// file is one file of the package.
type file struct {
	name string
	text []byte
}

// files returns what the package is about: the request, the certificates of K18 and the evidence.
func (m Maker) files(request requests.Request, found Evidence, now time.Time) ([]file, error) {
	about, err := readable("request.json", m.describe(request, found.Earlier, now))
	if err != nil {
		return nil, err
	}
	made := []file{about}
	var certificates []string
	for _, each := range request.Keys {
		if each.Certificate.Text != "" {
			certificates = append(certificates, each.Certificate.Text)
		}
	}
	if len(certificates) > 0 {
		text := "[\n" + strings.Join(certificates, ",\n") + "\n]\n"
		made = append(made, file{"certificates.json", []byte(text)})
	}
	evidence, err := m.evidence(request, found, now)
	return append(made, evidence), err
}

// readable returns a file for people as well as for programs.
func readable(name string, value any) (file, error) {
	text, err := json.Marshal(value, jsontext.WithIndent("  "))
	if err != nil {
		return file{}, fmt.Errorf("write %s: %w", name, err)
	}
	return file{name, append(text, '\n')}, nil
}

// line is one line of the evidence.
type line struct {
	Package    *heading       `json:"package,omitzero"`
	Checkpoint jsontext.Value `json:"checkpoint,omitzero"`
	Entry      jsontext.Value `json:"entry,omitzero"`
	Inclusion  []wire.Hash    `json:"inclusion,omitzero"`
	Withheld   bool           `json:"withheld,omitzero"`
	End        *end           `json:"end,omitzero"`
}

// heading is the first line.
type heading struct {
	Contract     string         `json:"contract"`
	ID           wire.ID        `json:"id"`
	Installation string         `json:"installation"`
	Created      wire.Timestamp `json:"created"`
	Selection    selection      `json:"selection"`
	Keys         jose.KeySet    `json:"keys"`
}

// selection says that not every entry of the time is there.
type selection struct {
	From wire.Timestamp `json:"from"`
	To   wire.Timestamp `json:"to"`
	Area wire.Area      `json:"area"`
}

// end is the last line, with the number of the others.
type end struct {
	Checkpoints int `json:"checkpoints"`
	Entries     int `json:"entries"`
}

// evidence returns the entries with their proofs and the checkpoint to which these lead.
func (m Maker) evidence(request requests.Request, found Evidence, now time.Time) (file, error) {
	lines := []line{
		{Package: &heading{
			Contract: evidenceContract, ID: request.ID, Installation: m.Installation, Created: wire.At(now),
			Selection: selection{wire.At(request.Opened), wire.At(now), request.Area}, Keys: found.Keys,
		}},
		{Checkpoint: found.Checkpoint},
	}
	for _, each := range found.Entries {
		// A proof without hashes is one too, so it is never left out.
		proof := append([]wire.Hash{}, each.Inclusion...)
		lines = append(lines, line{Entry: each.Text, Inclusion: proof, Withheld: each.Withheld})
	}
	lines = append(lines, line{End: &end{Checkpoints: 1, Entries: len(found.Entries)}})
	var text bytes.Buffer
	for _, each := range lines {
		written, err := json.Marshal(each)
		if err != nil {
			return file{}, fmt.Errorf("write the evidence: %w", err)
		}
		text.Write(append(written, '\n'))
	}
	return file{"package.jsonl", text.Bytes()}, nil
}

// manifest names every file but itself and the signature.
type manifest struct {
	Request      wire.ID              `json:"request"`
	Installation string               `json:"installation"`
	Created      wire.Timestamp       `json:"created"`
	Files        map[string]wire.Hash `json:"files"`
}

// index returns the manifest over files.
func (m Maker) index(request wire.ID, files []file, now time.Time) (file, error) {
	made := manifest{request, m.Installation, wire.At(now), map[string]wire.Hash{}}
	for _, each := range files {
		made.Files[each.name] = wire.SHA256(each.text)
	}
	text, err := wire.Canonical(made)
	return file{"manifest.json", text}, err
}

// pack returns the ZIP archive with the files.
func pack(files []file, now time.Time) ([]byte, error) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, each := range files {
		entry, err := writer.CreateHeader(&zip.FileHeader{
			Name: each.name, Method: zip.Deflate, Modified: now.UTC(),
		})
		if err == nil {
			_, err = entry.Write(each.text)
		}
		if err != nil {
			return nil, fmt.Errorf("pack %s: %w", each.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("pack the proof: %w", err)
	}
	return archive.Bytes(), nil
}
