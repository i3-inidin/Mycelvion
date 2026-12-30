// The way of the catalogues from K03 into a unit.

package catalogue

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	purpose = "system.catalogues"
	// firstPause is the time between two questions until there is a catalogue, pause afterwards.
	firstPause = 2 * time.Second
	pause      = time.Minute
)

// Follower has the current catalogues. Those it has read stay in use while K03 cannot be reached:
// they change only with a second person, and K03 decides about every single access anyway.
type Follower struct {
	calls  *client.Client
	errors *problem.Catalogue
	log    *slog.Logger

	mu      sync.RWMutex
	current *Catalogue
	tag     string
}

// NewFollower returns a follower without a catalogue. The client is one for K03 without tokens, the
// error catalogue that of the component.
func NewFollower(calls *client.Client, failures *problem.Catalogue, log *slog.Logger) *Follower {
	return &Follower{calls: calls, errors: failures, log: log}
}

// Run asks K03 every minute until the context ends.
func (f *Follower) Run(ctx context.Context) error {
	failing := false
	for ctx.Err() == nil {
		err := f.poll(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			f.log.Warn("catalogues not received", "error", err)
		}
		failing = err != nil
		wait := pause
		if f.Current() != nil {
			wait = firstPause
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	return nil
}

// Catalogue returns the current catalogues. Without any the component cannot know how content has to
// be protected, so this is a halt.
func (f *Follower) Catalogue() (*Catalogue, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.current == nil {
		return nil, f.errors.New("halted.provider", problem.WithCause(errNone))
	}
	return f.current, nil
}

// errNone is the reason until K03 has answered once.
var errNone = errors.New("no catalogues from k03 yet")

// Current returns an error while there are no catalogues; it is a condition for readiness.
func (f *Follower) Current() error {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.current == nil {
		return errNone
	}
	return nil
}

// poll asks once and takes over what has changed.
func (f *Follower) poll(ctx context.Context) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	input := client.Input{}
	if f.tag != "" {
		input.Header = http.Header{"If-None-Match": {f.tag}}
	}
	output, err := f.calls.Call(ctx, "getCatalogues", input, nil)
	if err != nil || output.Status == http.StatusNotModified {
		return err
	}
	read, err := Read(output.Body)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current, f.tag = read, output.Header.Get("ETag")
	f.log.Info("catalogues", "version", read.Version)
	return nil
}
