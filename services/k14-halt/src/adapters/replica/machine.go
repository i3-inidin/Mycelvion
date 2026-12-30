// The state machine of raft: every node applies the same commands and so has the same book.

package replica

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// machine keeps the book. It is the raft.FSM of a node.
type machine struct {
	mu   sync.RWMutex
	book halts.Book
	// position is the place in the log of the last command that the book contains.
	position uint64
	// broken is why the book is no longer the one of the other nodes.
	broken error
	// changed is closed with the next command.
	changed chan struct{}
}

// applied is the answer to a command: its place in the log and what it has led to.
type applied struct {
	Position uint64        `json:"position"`
	Outcome  halts.Outcome `json:"outcome"`
}

// image is the content of a snapshot.
type image struct {
	Position uint64     `json:"position"`
	Book     halts.Book `json:"book"`
}

// newMachine returns a machine with an empty book.
func newMachine() *machine {
	return &machine{changed: make(chan struct{})}
}

// Apply implements raft.FSM. A command that cannot be read is damaged or comes from a newer version.
// Whatever it says, this node does not know it, so its book does not count any more.
func (m *machine) Apply(entry *raft.Log) any {
	var command halts.Command
	err := json.Unmarshal(entry.Data, &command, json.RejectUnknownMembers(true))
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil && m.broken == nil {
		m.broken = fmt.Errorf("command %d of the log cannot be read: %w", entry.Index, err)
	}
	if m.broken != nil {
		return m.broken
	}
	outcome := m.book.Apply(command)
	m.position = entry.Index
	m.announce()
	return applied{entry.Index, outcome}
}

// announce wakes those who wait for a change; the lock is held.
func (m *machine) announce() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// Snapshot implements raft.FSM.
func (m *machine) Snapshot() (raft.FSMSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.broken != nil {
		return nil, m.broken
	}
	text, err := json.Marshal(&image{m.position, m.book})
	if err != nil {
		return nil, fmt.Errorf("encode snapshot: %w", err)
	}
	return snapshot(text), nil
}

// Restore implements raft.FSM.
func (m *machine) Restore(source io.ReadCloser) error {
	defer func() { _ = source.Close() }()
	var read image
	if err := json.UnmarshalRead(source, &read, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("read snapshot: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.position, m.book, m.broken = read.Position, read.Book, nil
	m.announce()
	return nil
}

// snapshot is an encoded image.
type snapshot []byte

// Persist implements raft.FSMSnapshot.
func (s snapshot) Persist(sink raft.SnapshotSink) error {
	if _, err := sink.Write(s); err != nil {
		return errors.Join(err, sink.Cancel())
	}
	return sink.Close()
}

// Release implements raft.FSMSnapshot.
func (s snapshot) Release() {}

// read gives the book to a function, which must neither keep nor change it.
func (m *machine) read(read func(book *halts.Book)) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	read(&m.book)
}

// at returns the place of the last command in the book, the channel that is closed with the next one,
// and why the book does not count.
func (m *machine) at() (position uint64, changed <-chan struct{}, broken error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.position, m.changed, m.broken
}

// wait returns as soon as the book contains the command at a place of the log.
func (m *machine) wait(ctx context.Context, position uint64) error {
	for {
		reached, changed, broken := m.at()
		if broken != nil || reached >= position {
			return broken
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return fmt.Errorf("the book is at %d of %d: %w", reached, position, context.Cause(ctx))
		}
	}
}

// founded reports whether the cluster has a book.
func (m *machine) founded() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return !m.book.Founded.IsZero()
}
