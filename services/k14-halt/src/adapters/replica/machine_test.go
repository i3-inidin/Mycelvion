package replica

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// A node that cannot read a command no longer knows what is halted, and never says so again.
func TestUnreadable(t *testing.T) {
	m := newMachine()
	apply := func(index uint64, text string) any {
		return m.Apply(&raft.Log{Index: index, Data: []byte(text)})
	}
	command := newOrder("mail-gateway")
	command.At = wire.Now()
	readable, err := json.Marshal(&command)
	if err != nil {
		t.Fatal(err)
	}
	if result, understood := apply(3, string(readable)).(applied); !understood || result.Position != 3 {
		t.Fatalf("result %+v", result)
	}
	if _, isFault := apply(4, `{"at":"2027-01-04T09:00:00.000Z","from_the_future":{}}`).(error); !isFault {
		t.Error("a command with an unknown part was applied")
	}
	if _, isFault := apply(5, string(readable)).(error); !isFault {
		t.Error("the node goes on after a command that it could not read")
	}
	if err := m.wait(t.Context(), 3); err == nil {
		t.Error("the node still vouches for its book")
	}
	if _, err := m.Snapshot(); err == nil {
		t.Error("the node keeps a snapshot of a book that does not count")
	}
}

// Whoever waits for a command goes on as soon as it is in the book.
func TestWait(t *testing.T) {
	m := newMachine()
	ended := make(chan error, 1)
	go func() { ended <- m.wait(t.Context(), 1) }()
	command := halts.Command{At: wire.Now()}
	text, err := json.Marshal(&command)
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(&raft.Log{Index: 1, Data: text})
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(patience):
		t.Error("still waiting")
	}
}
