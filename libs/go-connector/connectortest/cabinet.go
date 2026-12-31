// A source in memory, and the adapter that reads it.

package connectortest

import (
	"context"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
)

// The questions that a worker asks the cabinet.
const (
	Changes = "changes"
	Content = "content"
	Rights  = "rights"
)

// Cabinet is a source in memory with its adapter. It gives tokens, and it says who may read an item.
type Cabinet struct {
	mu      sync.Mutex
	papers  map[string]paper
	changes []connector.Change
	// known is the oldest token that the cabinet knows.
	known int
	pause time.Duration
	fault func(question, id string) error
	asked []string
}

// paper is an item of the cabinet.
type paper struct {
	connector.Item
	content string
	rights  connector.Rights
}

// NewCabinet returns a source without items.
func NewCabinet() *Cabinet {
	return &Cabinet{papers: map[string]paper{}, fault: func(_, _ string) error { return nil }}
}

// Set makes an item or changes it.
func (c *Cabinet) Set(item connector.Item, content string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item.Version, item.Modified = strconv.Itoa(len(c.changes)+1), time.Now()
	c.papers[item.ID] = paper{item, content, c.papers[item.ID].rights}
	c.changes = append(c.changes, connector.Change{Item: item})
}

// Put implements Source.
func (c *Cabinet) Put(_ *testing.T, name, content string) {
	c.Set(connector.Item{ID: name, Container: "drawer", MediaType: "text/plain", Title: name}, content)
}

// Remove implements Source.
func (c *Cabinet) Remove(_ *testing.T, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.papers, name)
	c.changes = append(c.changes, connector.Change{Item: connector.Item{ID: name}, Gone: true})
}

// Away implements Source.
func (c *Cabinet) Away(_ *testing.T, away bool) {
	c.Fail(func(_, _ string) error {
		if away {
			return connector.ErrAway
		}
		return nil
	})
}

// Allow says who may read an item from now on. The content stays as it is.
func (c *Cabinet) Allow(name string, rights connector.Rights) {
	c.mu.Lock()
	defer c.mu.Unlock()
	found := c.papers[name]
	found.rights = rights
	c.papers[name] = found
	c.changes = append(c.changes, connector.Change{Item: found.Item, Shared: true})
}

// Fail sets the error with which the cabinet answers a question, about an item or about everything.
func (c *Cabinet) Fail(fault func(question, id string) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fault = fault
}

// Forget makes the tokens unknown that the cabinet has given so far.
func (c *Cabinet) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changes = append(c.changes, connector.Change{})
	c.known = len(c.changes)
}

// Slow lets every answer about an item take a while.
func (c *Cabinet) Slow(pause time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pause = pause
}

// Asked returns the questions so far, with the item that they were about.
func (c *Cabinet) Asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.asked)
}

// Changes implements connector.Adapter.
func (c *Cabinet) Changes(
	ctx context.Context, since string, visit func(connector.Change) error,
) (until string, err error) {
	if _, err := c.answer(ctx, Changes, since); err != nil {
		return "", err
	}
	shown, until, err := c.shown(since)
	if err != nil {
		return "", err
	}
	for _, change := range shown {
		if err := visit(change); err != nil {
			return "", err
		}
	}
	return until, nil
}

// shown returns every item there is, or those that have changed since a token, each of them once.
func (c *Cabinet) shown(since string) (shown []connector.Change, until string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	until = strconv.Itoa(len(c.changes))
	if since == "" {
		for _, name := range slices.Sorted(maps.Keys(c.papers)) {
			shown = append(shown, connector.Change{Item: c.papers[name].Item})
		}
		return shown, until, nil
	}
	first, err := strconv.Atoi(since)
	if err != nil || first < c.known {
		return nil, "", connector.ErrUnknownToken
	}
	changed := map[string]connector.Change{}
	var order []string
	for _, change := range c.changes[first:] {
		earlier, known := changed[change.ID]
		if !known {
			order = append(order, change.ID)
		}
		change.Shared = change.Shared || earlier.Shared
		changed[change.ID] = change
	}
	for _, name := range order {
		shown = append(shown, changed[name])
	}
	return shown, until, nil
}

// Content implements connector.Adapter.
func (c *Cabinet) Content(ctx context.Context, item connector.Item) (io.ReadCloser, error) {
	found, err := c.answer(ctx, Content, item.ID)
	return io.NopCloser(strings.NewReader(found.content)), err
}

// Rights implements connector.Sharing.
func (c *Cabinet) Rights(ctx context.Context, id string) (connector.Rights, error) {
	found, err := c.answer(ctx, Rights, id)
	return found.rights, err
}

// answer remembers a question and returns the item that it is about.
func (c *Cabinet) answer(ctx context.Context, question, id string) (paper, error) {
	c.mu.Lock()
	c.asked = append(c.asked, strings.TrimSpace(question+" "+id))
	found, known := c.papers[id]
	pause, err := c.pause, c.fault(question, id)
	c.mu.Unlock()
	if question == Changes || err != nil {
		return paper{}, err
	}
	if pause > 0 {
		select {
		case <-ctx.Done():
			return paper{}, context.Cause(ctx)
		case <-time.After(pause):
		}
	}
	if !known {
		return paper{}, connector.ErrGone
	}
	return found, nil
}
