package tree

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
)

// The operating system can hold a file operation up for any time. Its caller goes on, but nobody else
// gets at the log before the operation has ended, because it may still change the log.
func TestWorkKeepsItsTurnUntilItHasEnded(t *testing.T) {
	log := &Tree{turn: make(chan struct{}, 1)}
	short := func() context.Context {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	release := make(chan struct{})
	err := log.alone(short(), func() error {
		<-release
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the caller of work that hangs: %v", err)
	}
	err = log.alone(short(), func() error {
		t.Error("work started beside work that hangs")
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the next caller: %v", err)
	}
	close(release)
	if err := log.alone(t.Context(), func() error { return nil }); err != nil {
		t.Errorf("after the work has ended: %v", err)
	}
}

// The log of an epoch that has ended is still open when the next one begins, and nobody but the volume knows it.
func TestTheEndOfTheVolumeEndsTheWorkOnEveryLog(t *testing.T) {
	volume, err := Mount(treetest.Volume(t))
	if err != nil {
		t.Fatal(err)
	}
	logs := make([]*Tree, 0, 2)
	for _, epoch := range []uint64{1, 2} {
		log, err := volume.Open(epoch)
		if err != nil {
			t.Fatal(err)
		}
		logs = append(logs, log)
	}
	if err := volume.Close(); err != nil {
		t.Error(err)
	}
	for _, log := range logs {
		if log.ctx.Err() == nil {
			t.Errorf("Tessera still works on the log of epoch %d", log.epoch)
		}
	}
}
