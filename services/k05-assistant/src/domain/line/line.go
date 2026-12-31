// Package line keeps the number of answers in work within bounds. Who comes when all places are taken waits
// for one, and who would have to stand behind too many others is sent away at once (K05 LLD 6).
package line

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

// ErrFull says that too many are waiting already.
var ErrFull = errors.New("too many questions are waiting already")

// Line has places to work at, and room to wait for one.
type Line struct {
	places  chan struct{}
	room    int64
	waiting atomic.Int64
}

// New returns a line with so many places, and room for so many to wait.
func New(places, room int) *Line {
	return &Line{places: make(chan struct{}, places), room: int64(room)}
}

// Enter returns as soon as there is a place; those who wait get theirs in the order in which they came. The
// returned function gives the place back, and may be called more than once. The error is ErrFull, or the
// cause of the end of the context.
func (l *Line) Enter(ctx context.Context) (leave func(), err error) {
	leave = sync.OnceFunc(func() { <-l.places })
	select {
	case l.places <- struct{}{}:
		return leave, nil
	default:
	}
	defer l.waiting.Add(-1)
	if l.waiting.Add(1) > l.room {
		return nil, ErrFull
	}
	select {
	case l.places <- struct{}{}:
		return leave, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// Waiting returns how many wait for a place.
func (l *Line) Waiting() int { return int(l.waiting.Load()) }
