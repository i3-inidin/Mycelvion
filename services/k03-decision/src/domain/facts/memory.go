// The memory behind all facts: what another component has answered is used again for a short time.

package facts

import (
	"context"
	"maps"
	"sync"
	"time"
)

const (
	// maxEntries bounds a memory; when it is full, K03 asks more often.
	maxEntries = 50_000
	// maxQuestions is how many questions to one component run at a time.
	maxQuestions = 32
)

// memory keeps the answers of one component. Questions about the same thing at the same time are asked
// once.
type memory[K comparable, V any] struct {
	// ask returns an answer, and how long it may be used from the question on.
	ask func(ctx context.Context, about K) (V, time.Duration, error)
	// life is the longest time for which any answer is used.
	life  time.Duration
	slots chan struct{}

	mu      sync.Mutex
	entries map[K]*entry[V]
	swept   time.Time
}

// entry is a question, answered or under way. After done is closed, nobody changes it.
type entry[V any] struct {
	asked  time.Time
	done   chan struct{}
	answer V
	life   time.Duration
	err    error
}

// newMemory returns an empty memory above a component that can be asked.
func newMemory[K comparable, V any](
	life time.Duration, ask func(ctx context.Context, about K) (V, time.Duration, error),
) *memory[K, V] {
	return &memory[K, V]{
		ask: ask, life: life, slots: make(chan struct{}, maxQuestions), entries: map[K]*entry[V]{},
	}
}

// about returns the answers about several things, and when the oldest of them was asked for. When one
// thing gets no answer, that is an error; a part of the answers would lead to a wrong decision.
func (m *memory[K, V]) about(ctx context.Context, things []K) (map[K]V, time.Time, error) {
	asked := make(map[K]*entry[V], len(things))
	for _, each := range things {
		asked[each] = m.entry(ctx, each)
	}
	answers, oldest := make(map[K]V, len(asked)), time.Time{}
	for each, found := range asked {
		select {
		case <-found.done:
		case <-ctx.Done():
			return nil, time.Time{}, ctx.Err()
		}
		if found.err != nil {
			return nil, time.Time{}, found.err
		}
		answers[each] = found.answer
		if oldest.IsZero() || found.asked.Before(oldest) {
			oldest = found.asked
		}
	}
	return answers, oldest, nil
}

// forget drops the answer about a thing, because something about it has changed. A question that is
// under way may still get the old answer; the next one does not.
func (m *memory[K, V]) forget(about K) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, about)
}

// forgetIf drops the answers about all things that match.
func (m *memory[K, V]) forgetIf(matches func(about K) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.entries, func(about K, _ *entry[V]) bool { return matches(about) })
}

// forgetAll drops all answers.
func (m *memory[K, V]) forgetAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.entries)
}

// age returns the age of the oldest answer that may still be used, or zero without any.
func (m *memory[K, V]) age() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	var oldest time.Duration
	for _, each := range m.entries {
		if m.current(each) {
			oldest = max(oldest, time.Since(each.asked))
		}
	}
	return oldest
}

// current reports whether an entry may still be used. How long an answer lives is known when it is
// there; until then everybody waits for it, but not longer than for any other.
func (m *memory[K, V]) current(found *entry[V]) bool {
	life := m.life
	select {
	case <-found.done:
		life = found.life
	default:
	}
	return time.Since(found.asked) < life
}

// entry returns the current entry about a thing and asks if there is none.
func (m *memory[K, V]) entry(ctx context.Context, about K) *entry[V] {
	m.mu.Lock()
	defer m.mu.Unlock()
	if found, known := m.entries[about]; known && m.current(found) {
		return found
	}
	m.makeRoom()
	asked := &entry[V]{asked: time.Now(), done: make(chan struct{})}
	m.entries[about] = asked
	// Others may wait for the same answer, so it does not end with the call that asked first.
	go m.fill(context.WithoutCancel(ctx), about, asked)
	return asked
}

// fill asks and wakes everybody who waits. A failure is not kept: the next question asks again.
func (m *memory[K, V]) fill(ctx context.Context, about K, asked *entry[V]) {
	m.slots <- struct{}{}
	defer func() { <-m.slots }()
	answer, life, err := m.ask(ctx, about)
	asked.answer, asked.life, asked.err = answer, min(life, m.life), err
	if err != nil {
		m.mu.Lock()
		if m.entries[about] == asked {
			delete(m.entries, about)
		}
		m.mu.Unlock()
	}
	close(asked.done)
}

// makeRoom removes answers that are too old, every now and then, and any answers when there are too
// many.
func (m *memory[K, V]) makeRoom() {
	full := len(m.entries) >= maxEntries
	if !full && time.Since(m.swept) < m.life {
		return
	}
	m.swept = time.Now()
	for about, each := range m.entries {
		if !m.current(each) {
			delete(m.entries, about)
		}
	}
	// A tenth goes at once, so that a full memory is not searched for every new thing.
	for about := range m.entries {
		if len(m.entries) < maxEntries/10*9 {
			break
		}
		delete(m.entries, about)
	}
}
