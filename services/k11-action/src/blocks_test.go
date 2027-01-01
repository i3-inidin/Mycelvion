// What guardians say about the action tokens of K11, over the event transport.

package main

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/guardians"
)

// guardian connects K20 and returns how a guardian with this name says that it has stopped an action token.
func (s *stage) guardian(name string) func(token wire.ID, nothingSent bool) {
	s.t.Helper()
	var bus *events.Bus
	_, err := unittest.Run(s.t, s.Installation, "k20", s.settings,
		func(_ context.Context, base *unit.Base) (err error) {
			bus, err = events.Connect(base, guardians.Events)
			return err
		})
	if err != nil {
		s.t.Fatal(err)
	}
	return func(token wire.ID, nothingSent bool) {
		s.t.Helper()
		event, err := bus.New(wire.NewID(), "k20.blocked", map[string]any{
			"guardian": name, "protocol": "smtp", "reason": "limit", "token": token,
			"nothing_sent": nothingSent, "evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)},
		})
		if err != nil {
			s.t.Fatal(err)
		}
		s.wait("the transport takes the event", func() bool { return bus.Publish(s.t.Context(), event) == nil })
	}
}

// blocks returns the declarations whose tokens K11 knows to be stopped by the guardian of the mail.
func (s *stage) blocks() (found []string) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(s.t.Context(), "SELECT declaration::text FROM block WHERE guardian = 'k20-smtp'")
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

func TestK11KeepsWhatAGuardianHasStopped(t *testing.T) {
	s := start(t)
	by, other, third := s.first(), s.first(), s.first()
	proven, open := s.allowed(by, by.mail(lunch)), s.allowed(other, other.mail(lunch))
	last := s.allowed(third, third.mail(lunch))
	say := s.guardian("k20-smtp")
	say(s.token(open.ID), false)
	say(wire.NewID(), true)
	say(s.token(proven.ID), true)
	say(s.token(proven.ID), true)
	say(s.token(last.ID), true)
	// The events come in their order, so with the last one every other has been heard, the repeated one, too.
	s.wait("the last statement is kept", func() bool { return slices.Contains(s.blocks(), string(last.ID)) })
	if found := s.blocks(); len(found) != 2 || !slices.Contains(found, string(proven.ID)) {
		t.Errorf("%v instead of %s and %s", found, proven.ID, last.ID)
	}
	if !slices.Contains(s.unit.Log.Messages(), "a guardian has stopped an action token that K11 does not know") {
		t.Errorf("%q", s.unit.Log.Messages())
	}
}

// token returns the ID of the action token of a declaration.
func (s *stage) token(declaration wire.ID) (found wire.ID) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), "SELECT record->>'token' FROM declaration WHERE id = $1",
			string(declaration)).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}
