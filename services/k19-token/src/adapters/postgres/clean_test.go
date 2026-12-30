package postgres_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// clean lets both instances clean up at once.
func (s *stage) clean() {
	together(len(s.instances), func(index int) {
		if err := s.instances[index].Clean(s.t.Context()); err != nil {
			s.t.Error(err)
		}
	})
}

// expectRows checks how many tokens and revocations are left.
func (s *stage) expectRows(when string, tokens, taken int) {
	s.t.Helper()
	gotTokens := s.count("SELECT count(*) FROM token")
	gotTaken := s.count("SELECT count(*) FROM revocation")
	if gotTokens != tokens || gotTaken != taken {
		s.t.Errorf("%s: %d tokens and %d revocations instead of %d and %d",
			when, gotTokens, gotTaken, tokens, taken)
	}
}

func TestOnlyWhatNobodyNeedsIsDeleted(t *testing.T) {
	made := open(t)
	made.issued(wire.NewID(), 1, "a payment")
	made.revoke(halt(revocations.Area, "finance"))
	before, err := made.instances[0].Position(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	made.clean()
	made.expectRows("at once", 1, 1)
	made.wait(59 * time.Minute)
	made.clean()
	made.expectRows("while an access token from before can still come", 1, 1)
	made.wait(2 * time.Minute)
	made.clean()
	made.expectRows("after an hour", 1, 0)
	// The token was valid for a minute, so its day is not over yet.
	made.wait(23*time.Hour - time.Minute + time.Second)
	made.clean()
	made.expectRows("after a day", 1, 0)
	made.wait(time.Minute)
	made.clean()
	made.expectRows("a day after its end", 0, 0)
	if after, err := made.instances[0].Position(t.Context()); err != nil || after != before {
		t.Errorf("the ledger stands at %+v instead of %+v, %v", after, before, err)
	}
}

func TestManyOldRowsAreDeleted(t *testing.T) {
	made := open(t)
	made.issued(wire.NewID(), 1, "a payment")
	made.execute(`INSERT INTO token (id, plan, step, attempt, state, has_left, expires, claims, request, content,
  run, reaches, seen, authorized, signed_in)
SELECT copy.id, copy.id, step, attempt, state, has_left, expires, claims, copy.id::text, content,
  run, reaches, seen, authorized, signed_in
FROM token, (SELECT uuidv7() AS id FROM generate_series(1, 2500)) AS copy`)
	made.wait(25 * time.Hour)
	made.clean()
	made.expectRows("a day after their end", 0, 0)
}
