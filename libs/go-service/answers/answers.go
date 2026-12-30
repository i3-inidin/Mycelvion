// Package answers keeps what another component has answered for as long as that component allows, so
// that many calls that need the same answer ask once. It never uses an answer longer, not even when
// the other component does not answer any more.
package answers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Ask gets the answer about something and how long it may be used again, counted from the question.
// Others may wait for the same answer. Therefore the context has neither the token of a person nor
// the deadline of the call that asks first, and Ask sets a limit of its own.
type Ask[K comparable, A any] func(ctx context.Context, about K) (A, time.Duration, error)

// Kept are the answers to one kind of question.
type Kept[K comparable, A any] struct {
	question  Ask[K, A]
	catalogue *problem.Catalogue
	most      int

	mu    sync.Mutex
	known map[K]*answer[A]
}

// answer is an answer, or a question that is under way. After done is closed nobody changes it.
type answer[A any] struct {
	done  chan struct{}
	value A
	err   error
	// until is when the answer is over; it is zero while the question is under way.
	until time.Time
}

// Keep returns an empty memory for the answers to a question. It remembers at most the given number
// of them; with more things at a time some are asked about more often.
func Keep[K comparable, A any](most int, catalogue *problem.Catalogue, question Ask[K, A]) *Kept[K, A] {
	return &Kept[K, A]{question: question, catalogue: catalogue, most: most, known: map[K]*answer[A]{}}
}

// Of returns the answer about something. A failure goes to everybody who waits for the same answer
// and is not kept, so the next call asks again.
func (k *Kept[K, A]) Of(ctx context.Context, about K) (A, error) {
	found := k.find(ctx, about)
	select {
	case <-found.done:
		return found.value, found.err
	case <-ctx.Done():
		var none A
		return none, k.catalogue.New("unavailable.deadline", problem.WithCause(context.Cause(ctx)))
	}
}

// Forget drops the answers that match, because what they say has changed. A question that is under
// way still answers those who asked before, but nobody who asks from now on.
func (k *Kept[K, A]) Forget(matches func(about K) bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for about := range k.known {
		if matches(about) {
			delete(k.known, about)
		}
	}
}

// find returns an answer that is still good or under way, or asks.
func (k *Kept[K, A]) find(ctx context.Context, about K) *answer[A] {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	if found, known := k.known[about]; known && (found.until.IsZero() || now.Before(found.until)) {
		return found
	}
	if len(k.known) >= k.most {
		k.makeRoom(now)
	}
	asked := &answer[A]{done: make(chan struct{})}
	k.known[about] = asked
	go k.ask(context.WithoutCancel(ctx), about, asked)
	return asked
}

// ask asks on the component's own account, in the run of the call that needs the answer first, and
// wakes everybody who waits.
func (k *Kept[K, A]) ask(ctx context.Context, about K, asked *answer[A]) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline = nil, time.Time{}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	began := time.Now()
	value, age, err := k.question(ctx, about)

	k.mu.Lock()
	defer k.mu.Unlock()
	asked.value, asked.err, asked.until = value, err, began.Add(age)
	if (err != nil || age <= 0) && k.known[about] == asked {
		delete(k.known, about)
	}
	close(asked.done)
}

// makeRoom removes the answers that are over. If that is not enough, all others go too, because they
// can be asked for again; who waits for one of them gets it all the same.
func (k *Kept[K, A]) makeRoom(now time.Time) {
	for about, each := range k.known {
		if !each.until.IsZero() && !now.Before(each.until) {
			delete(k.known, about)
		}
	}
	if len(k.known) >= k.most {
		clear(k.known)
	}
}

// MaxAge returns how long an answer may be used again according to its header Cache-Control. Without a
// word about it that is not at all.
func MaxAge(header http.Header) time.Duration {
	for directive := range strings.SplitSeq(header.Get("Cache-Control"), ",") {
		text, named := strings.CutPrefix(strings.TrimSpace(directive), "max-age=")
		if seconds, err := strconv.ParseUint(text, 10, 31); named && err == nil {
			return time.Duration(seconds) * time.Second
		}
	}
	return 0
}
