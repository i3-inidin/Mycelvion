// Package eventstream reads Server-Sent Events. It serves the streams between our own components and
// those of systems outside, e.g. model providers.
package eventstream

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
)

// maxEvent bounds one event.
const maxEvent = 4 << 20

// Event is one message of a stream. Its name is empty when the sender gives none.
type Event struct {
	Name string
	Data []byte
}

// Reader splits a stream into events.
type Reader struct {
	lines *bufio.Scanner
	alive func()
}

// NewReader returns a reader of a stream. If alive is not nil, it is called for every line, also for a
// comment, by which the sender shows that it is still there.
func NewReader(stream io.Reader, alive func()) *Reader {
	lines := bufio.NewScanner(stream)
	lines.Buffer(nil, maxEvent)
	return &Reader{lines, alive}
}

// Next returns the next event. The end of the stream is the error io.EOF; an event that is not
// complete by then is lost, as the standard asks for.
func (r *Reader) Next() (Event, error) {
	var name string
	var data [][]byte
	size := 0
	for r.lines.Scan() {
		if r.alive != nil {
			r.alive()
		}
		line := r.lines.Text()
		if line == "" {
			if len(data) > 0 {
				return Event{name, bytes.Join(data, []byte("\n"))}, nil
			}
			name = ""
			continue
		}
		// A comment begins with a colon, so its field has no name.
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			if size += len(value); size > maxEvent {
				return Event{}, fmt.Errorf("event of more than %d bytes", maxEvent)
			}
			data = append(data, []byte(value))
		}
	}
	if err := r.lines.Err(); err != nil {
		return Event{}, fmt.Errorf("read stream: %w", err)
	}
	return Event{}, io.EOF
}
