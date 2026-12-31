// Package announce lets the evidence chain and K02 know which sessions have ended (K01 LLD part 4, 3).
// What they have to know is part of the change that ends a session, and waits in the outbox of the unit's
// database until they take it. So nothing gets lost when one of them does not answer, and nobody has to
// wait for them to sign out.
package announce

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// The kinds of messages in the outbox. None of them waits for the other.
const (
	entryKind    = "entry"
	providerKind = "k02"
)

// purpose is that of everything K01 does for a session by itself.
const purpose = "system.sessions"

// Journal writes the end of a session into the evidence chain.
type Journal interface {
	Over(ctx context.Context, id wire.ID, how session.End) error
}

// Ends lets others know about ends of sessions. It implements postgres.Announcer.
type Ends struct {
	journal Journal
	k02     *client.Client
	entries *outbox.Relay
	calls   *outbox.Relay
}

// NewEnds returns the ends over a database. The client calls K02.
func NewEnds(database *store.Store, journal Journal, k02 *client.Client, log *slog.Logger) *Ends {
	made := &Ends{journal: journal, k02: k02}
	made.entries = outbox.NewStep(database, log, entryKind, made.prove)
	made.calls = outbox.NewStep(database, log, providerKind, made.tell)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something has to wait.
func (e *Ends) Attach(base *unit.Base) {
	base.Health.AddNotice("evidence of ended sessions", e.entries.Waiting)
	base.Health.AddNotice("ended sessions at k02", e.calls.Waiting)
	base.Go("evidence of ended sessions", e.entries.Run)
	base.Go("ended sessions at k02", e.calls.Run)
}

// ended is what waits in the outbox about a session.
type ended struct {
	Session wire.ID     `json:"session"`
	How     session.End `json:"how"`
	// Run is that of the sign-in, which has all entries of the session.
	Run wire.ID `json:"run"`
	// Ends is when the session would have ended in any case.
	Ends wire.Timestamp `json:"ends"`
}

// Announce implements postgres.Announcer. K02 hears about every end, also about one by time: it may have
// given a token meanwhile of which K01 does not know any more, and would keep the session for as long as it
// waits for the next one. One that has ended there already is no error for it.
func (e *Ends) Announce(ctx context.Context, tx pgx.Tx, over *session.Session, how session.End) error {
	content, err := json.Marshal(ended{Session: over.ID, How: how, Run: over.Run, Ends: wire.At(over.Ends)})
	if err != nil {
		return fmt.Errorf("end of a session: %w", err)
	}
	for _, kind := range []string{entryKind, providerKind} {
		if err := outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: kind, Content: content}); err != nil {
			return err
		}
	}
	return nil
}

// prove writes the entry about the end of a session.
func (e *Ends) prove(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	over, err := read(message)
	if err != nil {
		return err
	}
	ctx, cancel := over.within(ctx)
	defer cancel()
	return e.journal.Over(ctx, over.Session, over.How)
}

// tell ends a session at K02, unless it has run out there by itself.
func (e *Ends) tell(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	over, err := read(message)
	if err != nil || !time.Now().Before(over.Ends.Time) {
		return err
	}
	ctx, cancel := over.within(ctx)
	defer cancel()
	_, err = e.k02.Call(ctx, "endSession", client.Input{Path: map[string]string{"session": string(over.Session)}}, nil)
	return err
}

// read returns what a message says.
func read(message outbox.Message) (ended, error) {
	var over ended
	if err := json.Unmarshal(message.Content, &over); err != nil {
		return ended{}, fmt.Errorf("end of a session in the outbox: %w", err)
	}
	return over, nil
}

// within returns the context of a call about a session. The person is not there any more, so K01 calls on
// its own account.
func (o ended) within(ctx context.Context) (context.Context, context.CancelFunc) {
	call := callctx.NewCall(purpose)
	call.Run = o.Run
	return callctx.With(ctx, call)
}
