package line_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/line"
)

// until returns as soon as so many wait.
func until(t *testing.T, of *line.Line, waiting int) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); of.Waiting() != waiting; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d wait, not %d", of.Waiting(), waiting)
		}
	}
}

func TestWhoWaitsGetsAPlaceInOrder(t *testing.T) {
	of := line.New(1, 2)
	leave, err := of.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 2)
	for index, name := range []string{"first", "second"} {
		go func() {
			next, err := of.Enter(t.Context())
			if err != nil {
				order <- err.Error()
				return
			}
			order <- name
			next()
		}()
		until(t, of, index+1)
	}
	if _, err := of.Enter(t.Context()); !errors.Is(err, line.ErrFull) {
		t.Errorf("behind two others one gets %v", err)
	}
	leave()
	leave()
	if came := []string{<-order, <-order}; !slices.Equal(came, []string{"first", "second"}) {
		t.Errorf("the order is %q", came)
	}
	until(t, of, 0)
	if again, err := of.Enter(t.Context()); err != nil {
		t.Errorf("a free line gives %v", err)
	} else {
		again()
	}
}

func TestWhoGivesUpLeavesTheLine(t *testing.T) {
	of, gone := line.New(1, 1), errors.New("gone")
	if _, err := of.Enter(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, end := context.WithCancelCause(t.Context())
	left := make(chan error, 1)
	go func() {
		_, err := of.Enter(ctx)
		left <- err
	}()
	until(t, of, 1)
	end(gone)
	if err := <-left; !errors.Is(err, gone) {
		t.Errorf("the end is %v", err)
	}
	until(t, of, 0)
}

func TestWithoutRoomNobodyWaits(t *testing.T) {
	of := line.New(1, 0)
	if _, err := of.Enter(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := of.Enter(t.Context()); !errors.Is(err, line.ErrFull) {
		t.Errorf("the second one gets %v", err)
	}
}
