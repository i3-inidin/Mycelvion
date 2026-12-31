// How texts travel to the program and back.

package presidio

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	// pieceSize bounds in bytes a text that the program gets as one, and all texts of a request together. The
	// program reads one request after the other, so with longer ones a short text would wait too long.
	pieceSize = 50_000
	// largest bounds an answer of the program.
	largest = 16 << 20
)

// piece is a part of a text that the program gets as a text of its own.
type piece struct {
	text string
	// of is the index of the whole text, and start the place of the piece in it.
	of, start int
}

// split cuts long texts into pieces.
func split(texts []string) []piece {
	var pieces []piece
	for index, text := range texts {
		for start := 0; start < len(text); {
			end := start + cut(text[start:])
			pieces = append(pieces, piece{text[start:end], index, start})
			start = end
		}
	}
	return pieces
}

// cut returns the length of the next piece. It ends with a line, or at least with a word, because nobody
// finds the name that lies in two pieces.
func cut(text string) int {
	if len(text) <= pieceSize {
		return len(text)
	}
	for _, end := range []string{"\n", " "} {
		if place := strings.LastIndex(text[:pieceSize], end); place >= 0 {
			return place + 1
		}
	}
	end := pieceSize
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return end
}

// batches puts pieces together for one request each.
func batches(pieces []piece) [][]piece {
	var together [][]piece
	size := pieceSize
	for _, each := range pieces {
		if size += len(each.text); size > pieceSize {
			together, size = append(together, nil), len(each.text)
		}
		last := len(together) - 1
		together[last] = append(together[last], each)
	}
	return together
}

// places returns where each character of the piece begins in the whole text, and at last its end.
func (p piece) places() []int {
	places := make([]int, 0, len(p.text)+1)
	for place := range p.text {
		places = append(places, p.start+place)
	}
	return append(places, p.start+len(p.text))
}

// ask sends a request and reads the answer. An error of the program can repeat a text, so only its status
// is told.
func (a *Analyzer) ask(ctx context.Context, method, path string, body, answer any) error {
	content := []byte(nil)
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode a question: %w", err)
		}
		content = encoded
	}
	request, err := http.NewRequestWithContext(ctx, method, a.address+path, bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("prepare a question: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := a.calls.Do(request)
	if err != nil {
		return fmt.Errorf("ask the program: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the program answers with status %d", response.StatusCode)
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, largest), answer); err != nil {
		return fmt.Errorf("read the answer of the program: %w", err)
	}
	return nil
}
