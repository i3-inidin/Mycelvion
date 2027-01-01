package budget_test

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// open starts K16 and returns it with the limits as K11 asks for them, and with the log of K11.
func open(t *testing.T) (*neighbourstest.Budget, *budget.Limits, *servicetest.Log) {
	t.Helper()
	kernel, log := trusttest.New(t), servicetest.NewLog()
	k16 := neighbourstest.NewBudget(t, kernel)
	calls := kernel.Client("k11", budget.Provider(k16.Address), kernel.Issuer.Session(neighbourstest.StepToken(1)))
	return k16, budget.New(calls, servicetest.Catalogue(t, "k11"), slog.New(log)), log
}

// mail is what a mail to three people needs.
var mail = declaration.Needs{
	Quantities: map[string]int64{"mail.per-agent-day": 1, "mail.per-recipient-day": 1},
	Recipients: []string{"ben@example.org", "eva@example.org", "kim@example.com"},
	Target:     neighbourstest.Mailbox, Tool: "mail-gateway",
}

func TestReserve(t *testing.T) {
	k16, limits, _ := open(t)
	room, err := limits.Reserve(neighbourstest.Within(t, neighbourstest.StepToken(1)), mail)
	if err != nil || len(room.Short) != 0 || room.Evidence.Sequence == 0 ||
		!slices.Contains(k16.Held(), room.Reservation) {
		t.Fatalf("%+v, %v", room, err)
	}
	asked := k16.Checks()[0]
	if asked.Quantities["mail.per-agent-day"] != 1 || len(asked.Quantities) != 2 {
		t.Errorf("quantities %v", asked.Quantities)
	}
	if !slices.Equal(asked.Keys.Recipients, mail.Recipients) ||
		!slices.Equal(asked.Keys.Domains, []string{"example.com", "example.org"}) {
		t.Errorf("recipients %q in %q", asked.Keys.Recipients, asked.Keys.Domains)
	}
	if asked.Keys.Target != neighbourstest.Mailbox || asked.Keys.Tool != "mail-gateway" {
		t.Errorf("target %s, tool %s", asked.Keys.Target, asked.Keys.Tool)
	}
	if token := asked.Call.Token; token == nil || token.Acting() != neighbourstest.Clerk ||
		asked.Call.Purpose != neighbourstest.Purpose {
		t.Errorf("asked for %+v with the purpose %s", token, asked.Call.Purpose)
	}
}

func TestAnActionWithoutRecipientsNamesNone(t *testing.T) {
	k16, limits, _ := open(t)
	needs := declaration.Needs{
		Quantities: map[string]int64{"files.per-agent-day": 1}, Target: "graph:drive/self", Tool: "graph",
	}
	if _, err := limits.Reserve(neighbourstest.Within(t, neighbourstest.StepToken(1)), needs); err != nil {
		t.Fatal(err)
	}
	if asked := k16.Checks()[0].Keys; asked.Recipients != nil || asked.Domains != nil {
		t.Errorf("%+v", asked)
	}
}

func TestTooLittleRoomIsAnAnswer(t *testing.T) {
	k16, limits, _ := open(t)
	k16.Exhaust("mail.per-recipient-day")
	room, err := limits.Reserve(neighbourstest.Within(t, neighbourstest.StepToken(1)), mail)
	if err != nil || room.Reservation != "" || room.Evidence.Sequence == 0 ||
		!slices.Equal(room.Short, []string{"mail.per-recipient-day"}) {
		t.Errorf("%+v, %v", room, err)
	}
}

func TestWithoutAnAnswerThereIsNoRoom(t *testing.T) {
	k16, limits, _ := open(t)
	for _, reason := range []string{"halted.halt", "halted.evidence", "internal.unexpected"} {
		k16.Fail("checkLimits", reason)
		room, err := limits.Reserve(neighbourstest.Within(t, neighbourstest.StepToken(1)), mail)
		if failure, known := problem.As(err); !known || failure.Code != "k11.halted.provider" ||
			failure.First().Code != "k16."+reason || room.Reservation != "" {
			t.Errorf("%s: %+v, %v", reason, room, err)
		}
	}
}

func TestK16HearsWhatBecameOfAnAction(t *testing.T) {
	k16, limits, log := open(t)
	ctx := neighbourstest.Within(t, neighbourstest.StepToken(1))
	var rooms []wire.ID
	for range 2 {
		room, err := limits.Reserve(ctx, mail)
		if err != nil {
			t.Fatal(err)
		}
		rooms = append(rooms, room.Reservation)
	}
	k16.Fail("commit", "halted.evidence")
	if err := limits.Close(ctx, rooms[0], true); err == nil || len(k16.Counted()) != 0 {
		t.Errorf("K16 has not answered: %v, %v", err, k16.Counted())
	}
	k16.Fail("commit", "")
	for range 2 {
		if err := limits.Close(ctx, rooms[0], true); err != nil {
			t.Error(err)
		}
	}
	if err := limits.Close(ctx, rooms[1], false); err != nil {
		t.Error(err)
	}
	if !slices.Equal(k16.Counted(), rooms[:1]) || len(k16.Held()) != 0 || len(log.Messages()) != 0 {
		t.Errorf("%v count, %v are held, log %q", k16.Counted(), k16.Held(), log.Messages())
	}
	// A reservation that K16 does not know stays unknown however often it is asked.
	if err := limits.Close(ctx, wire.NewID(), true); err != nil {
		t.Error(err)
	}
	if messages := log.Messages(); !slices.Equal(messages, []string{"k16 does not take what became of an action"}) {
		t.Errorf("log %q", messages)
	}
}

func TestRelease(t *testing.T) {
	k16, limits, log := open(t)
	ctx := neighbourstest.Within(t, neighbourstest.StepToken(1))
	room, err := limits.Reserve(ctx, mail)
	if err != nil {
		t.Fatal(err)
	}
	limits.Release(ctx, room.Reservation)
	if held := k16.Held(); len(held) != 0 || len(log.Messages()) != 0 {
		t.Errorf("K16 still holds %v, log %q", held, log.Messages())
	}
	// Nobody waits for a release, but operations can see that it has failed.
	limits.Release(ctx, room.Reservation)
	if messages := log.Messages(); !slices.Equal(messages, []string{"a reservation stays until K16 ends it"}) {
		t.Errorf("log %q", messages)
	}
}
