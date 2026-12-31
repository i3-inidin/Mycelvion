package register

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// noon is when the first checkpoint of a test is signed.
var noon = time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)

// with adds a checkpoint for each size, one minute after the other from noon.
func (r *Register) with(t *testing.T, epoch uint64, sizes ...uint64) {
	t.Helper()
	keys := checkpointtest.New(t, "1")
	last, err := r.newest(t)
	if err != nil && !errors.Is(err, checkpoints.ErrNotFound) {
		t.Fatal(err)
	}
	for index, size := range sizes {
		next := signed(t, keys, epoch, size)
		next.Created = wire.At(noon.Add(time.Duration(index) * time.Minute))
		r.add(t, last.Tree, next)
		last = next
	}
}

// over returns a time stamp over the checkpoint of a size.
func over(epoch, size uint64) stamps.Stamp {
	at := wire.At(noon.Add(time.Hour))
	return stamps.Stamp{
		Epoch: epoch, Size: size, Provider: "stamps.example", Token: fmt.Appendf(nil, "%d of %d", size, epoch),
		Time: at, Received: wire.At(at.Add(time.Second)),
	}
}

// same reports whether two time stamps are the same.
func (s *Stamps) same(one, other stamps.Stamp) bool {
	return one.Epoch == other.Epoch && one.Size == other.Size && one.Provider == other.Provider &&
		slices.Equal(one.Token, other.Token) && one.Time.Equal(other.Time.Time) &&
		one.Received.Equal(other.Received.Time)
}

// state returns how far the time stamps have come, with the gap apart from the rest.
func (s *Stamps) state(t *testing.T) stamps.State {
	t.Helper()
	state, err := s.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// written returns the entries that wait for the evidence chain, and removes them.
func (s *Stamps) written(t *testing.T) (entries []string) {
	t.Helper()
	relay := s.Relay(slog.New(slog.DiscardHandler), func(_ context.Context, _ wire.ID, entry stamps.Entry) error {
		entries = append(entries, fmt.Sprintf("%s@%d %s", entry.Type, entry.Version, entry.Fields))
		return nil
	})
	if err := relay.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	return entries
}

// uncovered checks that there is no time stamp for the checkpoint of a size.
func (s *Stamps) uncovered(t *testing.T, epoch, size uint64) {
	t.Helper()
	found, err := s.Covering(t.Context(), checkpoints.Tree{Epoch: epoch, Size: size})
	if !errors.Is(err, stamps.ErrNotFound) {
		t.Errorf("size %d of epoch %d is covered by %+v, %v", size, epoch, found, err)
	}
}

func TestWithoutCheckpointsNothingWaits(t *testing.T) {
	state := open(t).Stamps().state(t)
	if state.Checkpoint.Size != 0 || state.Stamp.Size != 0 || !state.Since.IsZero() || state.Gap != nil {
		t.Errorf("%+v", state)
	}
}

func TestATimeStampCoversWhatWasBefore(t *testing.T) {
	register := open(t)
	kept := register.Stamps()
	register.with(t, 1, 3, 5, 8)
	if state := kept.state(t); state.Checkpoint.Size != 8 || !state.Since.Equal(noon) || state.Stamp.Size != 0 {
		t.Errorf("before the first: %+v", state)
	}
	stamp := over(1, 5)
	added, err := kept.Add(t.Context(), stamp, stamps.Entry{Type: "k13.timestamp", Fields: map[string]int{"size": 5}})
	if err != nil || !added {
		t.Fatalf("%t, %v", added, err)
	}
	if state := kept.state(t); !kept.same(state.Stamp, stamp) || !state.Since.Equal(noon.Add(2*time.Minute)) {
		t.Errorf("after the first: %+v", state)
	}
	for _, size := range []uint64{3, 5} {
		if found, err := kept.Covering(t.Context(), checkpoints.Tree{Epoch: 1, Size: size}); err != nil ||
			!kept.same(found, stamp) {
			t.Errorf("size %d is covered by %+v, %v", size, found, err)
		}
	}
	kept.uncovered(t, 1, 8)
	added, err = kept.Add(t.Context(), stamp, stamps.Entry{Type: "k13.timestamp"})
	if err != nil || added {
		t.Errorf("the same once more: %t, %v", added, err)
	}
	if entries := kept.written(t); !slices.Equal(entries, []string{`k13.timestamp@2 {"size":5}`}) {
		t.Errorf("entries %q", entries)
	}
}

func TestAnEntryOfAnOlderReleaseIsSentWithoutAVersion(t *testing.T) {
	kept := open(t).Stamps()
	err := kept.store.Write(t.Context(), func(tx pgx.Tx) error {
		old := outbox.Message{ID: wire.NewID(), Kind: "k13.timestamp", Content: []byte(`{"size":5}`)}
		return outbox.Put(t.Context(), tx, old)
	})
	if err != nil {
		t.Fatal(err)
	}
	if entries := kept.written(t); !slices.Equal(entries, []string{`k13.timestamp@0 {"size":5}`}) {
		t.Errorf("entries %q", entries)
	}
}

func TestATimeStampCoversItsEpochOnly(t *testing.T) {
	register := open(t)
	kept := register.Stamps()
	register.with(t, 1, 8)
	if _, err := kept.Add(t.Context(), over(1, 8)); err != nil {
		t.Fatal(err)
	}
	register.with(t, 2, 3)
	if state := kept.state(t); state.Stamp.Epoch != 1 || state.Checkpoint.Epoch != 2 || !state.Since.Equal(noon) {
		t.Errorf("%+v", state)
	}
	kept.uncovered(t, 2, 3)
	if added, err := kept.Add(t.Context(), over(2, 4)); err == nil {
		t.Errorf("a time stamp over no checkpoint: %t", added)
	}
}

func TestATimeStampEndsTheGap(t *testing.T) {
	register := open(t)
	kept := register.Stamps()
	register.with(t, 1, 3)
	gap := stamps.Gap{From: wire.At(noon), Reason: stamps.Outage}
	for range 2 {
		if err := kept.Begin(t.Context(), gap, stamps.Entry{Type: "system.timestamp.gap", Fields: gap}); err != nil {
			t.Fatal(err)
		}
	}
	if found := kept.state(t).Gap; found == nil || !found.From.Equal(noon) || found.Reason != stamps.Outage {
		t.Errorf("gap %+v", found)
	}
	if _, err := kept.Add(t.Context(), over(1, 3)); err != nil {
		t.Fatal(err)
	}
	if found := kept.state(t).Gap; found != nil {
		t.Errorf("after the time stamp: %+v", found)
	}
	if err := kept.Begin(t.Context(), gap); err != nil {
		t.Errorf("another gap: %v", err)
	}
	entry := `system.timestamp.gap@1 {"from":"2026-12-30T12:00:00.000Z","reason":"provider_outage"}`
	if entries := kept.written(t); !slices.Equal(entries, []string{entry}) {
		t.Errorf("entries %q", entries)
	}
}

// The unit was updated while an entry waited, and the type has another version now.
func TestAnEntryThatHasWaitedKeepsItsVersion(t *testing.T) {
	register := open(t)
	kept := register.Stamps()
	register.with(t, 1, 5)
	entry := stamps.Entry{Type: "k13.timestamp", Fields: map[string]int{"size": 5}}
	if _, err := kept.Add(t.Context(), over(1, 5), entry); err != nil {
		t.Fatal(err)
	}
	err := kept.store.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), trusttest.Aged)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if entries := kept.written(t); !slices.Equal(entries, []string{`k13.timestamp@1 {"size":5}`}) {
		t.Errorf("entries %q", entries)
	}
}
