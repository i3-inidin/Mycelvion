package halts

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// One person halts anything but the installation, at once.
func TestOrder(t *testing.T) {
	targets := map[Scope]string{
		Area: "sales", Agent: agent, Tool: "mail-gateway", ActionType: "offer.send",
		Task: string(wire.NewID()), Token: string(wire.NewID()), Key: "k19.action-token/k19@3",
	}
	for scope, target := range targets {
		t.Run(string(scope), func(t *testing.T) {
			f := newFixture(t)
			halt := f.order(anna, scope, target)
			if halt.State != Active || halt.Target != target ||
				!slices.Equal(halt.Authors, []wire.Pseudonym{anna}) {
				t.Errorf("halt %+v", halt)
			}
			if revoked := len(halt.FollowUps) == 1; revoked != (scope != Key) {
				t.Errorf("follow-ups %+v", halt.FollowUps)
			}
			entry := f.left([]string{"k14.halt active"}, []string{eventHalted})[0]
			change := entry.Halt
			if change.Scope != scope || change.Target != target || change.Authority != ByDecision ||
				change.ReasonHash != wire.SHA256([]byte(halt.Reason.Text)) || entry.Principal != anna {
				t.Errorf("entry %+v", change)
			}
		})
	}
}

// The installation needs two different people within ten minutes.
func TestInstallationNeedsTwoPeople(t *testing.T) {
	f := newFixture(t)
	pending := f.order(anna, Installation, "")
	if pending.State != Pending || !pending.ConfirmUntil.Equal(f.now.Add(secondPerson)) {
		t.Fatalf("halt %+v", pending)
	}
	f.left([]string{"k14.halt ordered"}, nil)
	f.refused(f.apply(Command{Confirm: &Confirm{Halt: pending.ID, Cause: cause(anna)}}), SamePerson)
	f.refused(f.apply(Command{Confirm: &Confirm{Halt: wire.NewID(), Cause: cause(bert)}}), Unknown)

	unseen := Confirm{Halt: pending.ID, Revision: pending.Revision + 1, Cause: cause(bert)}
	f.refused(f.apply(Command{Confirm: &unseen}), Changed)
	f.phase(pending.ID, Pending)

	confirm := Command{Confirm: &Confirm{Halt: pending.ID, Revision: pending.Revision, Cause: cause(bert)}}
	halt := f.halted(f.apply(confirm))
	if halt.State != Active || !halt.ConfirmUntil.IsZero() ||
		!slices.Equal(halt.Authors, []wire.Pseudonym{anna, bert}) {
		t.Errorf("halt %+v", halt)
	}
	entry := f.left([]string{"k14.halt active"}, []string{eventHalted})[0]
	if !entry.Halt.SecondPerson || entry.Principal != bert {
		t.Errorf("entry %+v", entry)
	}
	f.halted(f.apply(confirm))
	f.left(nil, nil)

	forgotten := f.order(anna, Installation, "")
	f.later(secondPerson - time.Millisecond)
	f.phase(forgotten.ID, Pending)
	f.later(time.Millisecond)
	f.phase(forgotten.ID, Lapsed)
	f.refused(f.apply(Command{Confirm: &Confirm{Halt: forgotten.ID, Cause: cause(bert)}}), WrongState)
	f.left([]string{"k14.halt ordered", "k14.halt lapsed"}, nil)
}

// A documented review stands for the second person.
func TestInstallationWithReview(t *testing.T) {
	f := newFixture(t)
	order := newOrder(anna, Installation, "")
	order.ReviewRef = "review/2027-01-04"
	halt := f.halted(f.apply(Command{Order: &order}))
	if halt.State != Active || halt.ReviewRef != order.ReviewRef {
		t.Errorf("halt %+v", halt)
	}
	entry := f.left([]string{"k14.halt active"}, []string{eventHalted})[0]
	if entry.Halt.Review != order.ReviewRef {
		t.Errorf("entry %+v", entry.Halt)
	}
}

// Two people who order the same at the same moment do not wait for each other.
func TestSecondPersonOrdersTheSame(t *testing.T) {
	f := newFixture(t)
	first := f.order(anna, Installation, "")
	if again := f.order(anna, Installation, ""); again.ID == first.ID || again.State != Pending {
		t.Errorf("the same person confirmed themselves: %+v", again)
	}
	readOnly := newOrder(bert, Installation, "")
	readOnly.Effect = ReadOnly
	if other := f.halted(f.apply(Command{Order: &readOnly})); other.State != Pending {
		t.Errorf("an order with another effect confirmed the first: %+v", other)
	}
	if halt := f.order(bert, Installation, ""); halt.ID != first.ID || halt.State != Active {
		t.Errorf("halt %+v, want %s", halt, first.ID)
	}
}

// A repeat finds the halt it has created; the same key with another order is a mistake.
func TestRepeatOfAnOrder(t *testing.T) {
	f := newFixture(t)
	order := newOrder(anna, Tool, "mail-gateway")
	halt := f.halted(f.apply(Command{Order: &order}))
	repeat := order
	repeat.ID = wire.NewID()
	if again := f.halted(f.apply(Command{Order: &repeat})); again.ID != halt.ID {
		t.Errorf("the repeat made the halt %s", again.ID)
	}
	other := order
	other.Content = wire.SHA256([]byte("another order"))
	f.refused(f.apply(Command{Order: &other}), KeyReused)
	if count := len(f.book.Halts("", 10)); count != 1 {
		t.Errorf("%d halts", count)
	}
	f.now = f.now.Add(useLife)
	if later := f.halted(f.apply(Command{Order: &repeat})); later.ID != repeat.ID {
		t.Error("the key is still known after a day")
	}
}

// The number of halts is limited, but the installation can always be halted.
func TestLimit(t *testing.T) {
	f := newFixture(t)
	for range maxOpen {
		f.book.Records = append(f.book.Records, &Record{Halt: Halt{
			ID: wire.NewID(), Scope: Tool, Target: "mail-gateway", State: Active,
			Authors: []wire.Pseudonym{anna}, Created: wire.At(f.now),
		}, Origin: origin()})
	}
	order := newOrder(anna, Tool, "crm-gateway")
	f.refused(f.apply(Command{Order: &order}), LimitReached)
	f.left(nil, nil)
	f.installation()
	for _, record := range f.book.Records[:2] {
		f.halted(f.approve(anna, record.ID, 1))
	}
	f.later(time.Minute)
	f.halted(f.apply(Command{Order: &order}))
}

// Events have an identifier that every node derives from the change.
func TestEventIdentifier(t *testing.T) {
	at := wire.At(time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC))
	id := eventID(at, "change/1")
	if _, err := wire.ParseID(string(id)); err != nil {
		t.Error(err)
	}
	if !id.Time().Equal(at.Time) || id != eventID(at, "change/1") || id == eventID(at, "change/2") {
		t.Errorf("identifier %s", id)
	}
}
