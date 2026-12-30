package tree

import (
	"context"
	"errors"
	"testing"
	"time"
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
