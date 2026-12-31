// What a component needs to verify the tokens of its callers without asking K02 for each one: the
// verification keys and the list of what was revoked (K02 LLD 4.3 and 6.4).

package tokens

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// pollPause is the time between two questions while there is a current list, firstPause while there is none:
	// until then no token can be verified, and whoever needs this component waits as well.
	pollPause  = 10 * time.Second
	firstPause = 2 * time.Second
	// maxAge is six missed polls: after that nobody can say any more what was revoked.
	maxAge = time.Minute
	// tokenLife is the longest life of a token with the clock skew; older cut-offs change nothing.
	tokenLife = 6 * time.Minute

	keysPurpose       = "system.verification-keys"
	revocationPurpose = "system.revocations"
)

// Revocations keeps the cut-off list of K02. It implements callctx.Cutoffs.
type Revocations struct {
	calls *client.Client
	log   *slog.Logger
	now   func() time.Time

	mu      sync.RWMutex
	cutoffs map[subject]time.Time
	// until is the time up to which K02 has told everything; read is when it said so.
	until, read time.Time
}

// subject is something that can be revoked.
type subject struct{ kind, id string }

// NewRevocations returns an empty list. Until Run has read it, no token can be verified.
func NewRevocations(calls *client.Client, log *slog.Logger) *Revocations {
	return &Revocations{calls: calls, log: log, now: time.Now, cutoffs: map[subject]time.Time{}}
}

// Run reads the list every ten seconds until the context ends, and every two seconds while there is none.
func (r *Revocations) Run(ctx context.Context) error {
	failing := false
	for ctx.Err() == nil {
		err := r.poll(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			r.log.Warn("list of revocations not received", "error", err)
		}
		failing = err != nil
		select {
		case <-ctx.Done():
		case <-time.After(r.pause()):
		}
	}
	return nil
}

// pause returns the time until the next question.
func (r *Revocations) pause() time.Duration {
	if r.Current() != nil {
		return firstPause
	}
	return pollPause
}

// RevokedBefore implements callctx.Cutoffs.
func (r *Revocations) RevokedBefore(_ context.Context, kind, id string) (time.Time, error) {
	if err := r.Current(); err != nil {
		return time.Time{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cutoffs[subject{kind, id}], nil
}

// Current returns an error when the list is too old; it is a condition for readiness.
func (r *Revocations) Current() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.read.IsZero() {
		return errors.New("no list of revocations from k02 yet")
	}
	if age := r.now().Sub(r.read); age >= maxAge {
		return fmt.Errorf("the list of revocations from k02 is %s old", age.Round(time.Second))
	}
	return nil
}

// poll reads what was revoked since the last time.
func (r *Revocations) poll(ctx context.Context) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(revocationPurpose))
	defer cancel()
	started := r.now()
	r.mu.RLock()
	since := r.until
	r.mu.RUnlock()
	if since.IsZero() {
		since = started.Add(-tokenLife)
	}
	var list struct {
		Until   wire.Timestamp `json:"until"`
		Entries []struct {
			Kind   string         `json:"kind"`
			ID     string         `json:"id"`
			Before wire.Timestamp `json:"revoked_before"`
		} `json:"entries"`
	}
	query := url.Values{"since": {wire.At(since).String()}}
	if _, err := r.calls.Call(ctx, "listRevocations", client.Input{Query: query}, &list); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range list.Entries {
		about := subject{entry.Kind, entry.ID}
		if entry.Before.After(r.cutoffs[about]) {
			r.cutoffs[about] = entry.Before.Time
		}
	}
	for about, cutoff := range r.cutoffs {
		if started.Sub(cutoff) > tokenLife {
			delete(r.cutoffs, about)
		}
	}
	r.until, r.read = list.Until.Time, started
	return nil
}

// Keys returns the verification keys of access tokens as K02 publishes them.
func Keys(calls *client.Client) *keys.Cache {
	return keys.NewCache(func(ctx context.Context) (jose.KeySet, error) {
		ctx, cancel := callctx.With(ctx, callctx.NewCall(keysPurpose))
		defer cancel()
		output, err := calls.Call(ctx, "jwks", client.Input{}, nil)
		if err != nil {
			return jose.KeySet{}, err
		}
		return jose.ParseKeySet(output.Body)
	})
}
