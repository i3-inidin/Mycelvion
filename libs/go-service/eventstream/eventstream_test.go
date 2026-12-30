package eventstream_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/eventstream"
)

func TestEventsOfAStream(t *testing.T) {
	stream := ": hello\r\n\r\nevent: note\r\ndata: first\r\n\r\n" + // lines may end in either way
		"event: forgotten\n\n" + // without data there is no event, and its name is not that of the next
		"id: 7\ndata:{\ndata: \"text\": 1}\n\n" +
		"data: cut off\n"
	lines := 0
	reader := eventstream.NewReader(strings.NewReader(stream), func() { lines++ })
	var got []string
	for {
		event, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, event.Name+"="+string(event.Data))
	}
	if want := []string{"note=first", "={\n\"text\": 1}"}; !slices.Equal(got, want) || lines != 12 {
		t.Errorf("events %q in %d lines", got, lines)
	}
}

func TestAnEventHasALimit(t *testing.T) {
	line := "data: " + strings.Repeat("x", 1<<20) + "\n"
	reader := eventstream.NewReader(strings.NewReader(strings.Repeat(line, 5)+"\n"), nil)
	if _, err := reader.Next(); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("an event of 5 MB: %v", err)
	}
}
