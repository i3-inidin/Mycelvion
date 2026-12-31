// Tests of how long a session goes on without another token, and that K01 learns it (K02 LLD part 4, 4).

package main

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

func TestK01LearnsHowLongASessionRests(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	_, first := door.session(ctx)
	if next, failure := door.goOn(ctx, first.Identity); failure != "" || first.Idle != 1800 || next.Idle != 1800 {
		t.Errorf("K01 reads %d s and then %d s, %s", first.Idle, next.Idle, failure)
	}
}

// The setting that counts is the one at the time of the request, also for sessions that began before.
func TestTheOperatorShortensSessionsThatLive(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	database := door.inside()
	_, first := door.session(ctx)
	if err := database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE session SET used = now() - interval '10 minutes'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	id := wire.ID(door.claim(first.Identity, "sid"))
	after := func(idle time.Duration) error {
		limits := signin.Limits{Life: time.Hour, Idle: idle}
		_, err := signin.NewSessions(nil, postgres.NewSessions(database), limits).Use(ctx, id)
		return err
	}
	if err := after(5 * time.Minute); !errors.Is(err, tokens.ErrNoSession) {
		t.Errorf("a session has rested for longer than the new setting allows: %v", err)
	}
	if err := after(15 * time.Minute); err != nil {
		t.Errorf("a session ends that has rested for less: %v", err)
	}
}
