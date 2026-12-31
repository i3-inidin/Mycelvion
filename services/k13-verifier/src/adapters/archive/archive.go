// Package archive reads the file of an audit package: the ZIP archive as K13 gives it away, or the file
// package.jsonl that somebody has taken out of it. It holds one line in memory at a time, so a package may
// be larger than the memory.
package archive

import (
	"archive/zip"
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/contracts"
)

const (
	// content is the name of the only file in an archive that counts.
	content = "package.jsonl"
	// longest is the length of a line that none reaches. An entry has at most 64 KB; escapes and proofs
	// come on top.
	longest = 1 << 20
	// magic is how a ZIP archive begins.
	magic = "PK"
)

// Package is a package that is being read.
type Package struct {
	contracts *contracts.Contracts
	lines     *bufio.Scanner
	number    int
	file      *os.File
	part      io.Closer
}

// Open opens the file of a package. Its lines are checked against the contracts.
func Open(path string, with *contracts.Contracts) (*Package, error) {
	file, err := os.Open(path) //nolint:gosec // the person who starts the program names the file
	if err != nil {
		return nil, fmt.Errorf("open the package: %w", err)
	}
	opened := &Package{contracts: with, file: file}
	text, err := opened.find()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open the package: %w", err), file.Close())
	}
	opened.lines = bufio.NewScanner(text)
	opened.lines.Buffer(nil, longest)
	return opened, nil
}

// find returns where the lines are.
func (p *Package) find() (io.Reader, error) {
	start := make([]byte, len(magic))
	if _, err := p.file.ReadAt(start, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if string(start) != magic {
		return p.file, nil
	}
	state, err := p.file.Stat()
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(p.file, state.Size())
	if err != nil {
		return nil, err
	}
	var found []*zip.File
	for _, each := range archive.File {
		if each.Name == content {
			found = append(found, each)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("the archive has %d files with the name %s instead of one", len(found), content)
	}
	part, err := found[0].Open()
	if err != nil {
		return nil, err
	}
	p.part = part
	return part, nil
}

// Next returns the next line, or io.EOF after the last one.
func (p *Package) Next() (auditpackage.Line, error) {
	if !p.lines.Scan() {
		if err := p.lines.Err(); err != nil {
			return auditpackage.Line{}, fmt.Errorf("line %d cannot be read: %w", p.number+1, err)
		}
		return auditpackage.Line{}, io.EOF
	}
	p.number++
	if err := p.contracts.CheckLine(p.lines.Bytes()); err != nil {
		return auditpackage.Line{}, fmt.Errorf("line %d %w", p.number, err)
	}
	var line auditpackage.Line
	if err := json.Unmarshal(p.lines.Bytes(), &line); err != nil {
		return auditpackage.Line{}, fmt.Errorf("line %d cannot be read: %w", p.number, err)
	}
	return line, nil
}

// Close closes the file.
func (p *Package) Close() error {
	if p.part == nil {
		return p.file.Close()
	}
	return errors.Join(p.part.Close(), p.file.Close())
}
