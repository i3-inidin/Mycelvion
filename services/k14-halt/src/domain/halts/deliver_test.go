package halts

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// What has arrived leaves the book, together with everything before it.
func TestSent(t *testing.T) {
	f := newFixture(t)
	f.order(anna, Tool, "mail/send")
	f.order(anna, Tool, "crm/update")
	f.order(anna, Tool, "crm/delete")
	f.apply(Command{Sent: &Sent{Entry: f.book.Journal[1].Key, Event: f.book.Events[0].ID}})
	if len(f.book.Journal) != 1 || len(f.book.Events) != 2 {
		t.Errorf("%d entries and %d events left", len(f.book.Journal), len(f.book.Events))
	}
	f.apply(Command{Sent: &Sent{Entry: "unknown"}})
	if len(f.book.Journal) != 1 || len(f.book.Events) != 2 {
		t.Error("something left the book without having arrived")
	}
}

// A follow-up is open until K19 confirms it, and again when the halt comes back.
func TestRevocations(t *testing.T) {
	f := newFixture(t)
	f.order(anna, Key, "k19.action-token/k19@3")
	id := f.order(anna, Agent, agent).ID
	first := f.book.Revocations()
	if len(first) != 1 || first[0].Halt != id || first[0].Scope != Agent || first[0].Target != agent {
		t.Fatalf("open %+v", first)
	}
	f.apply(Command{Sent: &Sent{Revoked: &first[0]}})
	if halt := f.phase(id, Active); halt.FollowUps[0].Done.IsZero() || len(f.book.Revocations()) != 0 {
		t.Errorf("follow-ups %+v", halt.FollowUps)
	}

	f.now = f.now.Add(time.Second)
	f.halted(f.approve(anna, id, 15))
	f.now = f.now.Add(time.Second)
	f.order(bert, Agent, agent)
	second := f.book.Revocations()
	if len(second) != 2 || second[0].Halt != id {
		t.Fatalf("open after the return %+v", second)
	}
	f.apply(Command{Sent: &Sent{Revoked: &first[0]}})
	if len(f.book.Revocations()) != 2 {
		t.Error("an old confirmation counts for the new revocation")
	}

	f.halted(f.approve(anna, id, 15))
	f.later(15 * time.Minute)
	if open := f.book.Revocations(); len(open) != 1 {
		t.Errorf("open for a halt that is over: %+v", open)
	}
}

// Entries that had to wait too long get a mark before them.
func TestLate(t *testing.T) {
	f := newFixture(t)
	late := Command{Late: new(origin())}
	f.order(anna, Tool, "mail/send")
	f.now = f.now.Add(Patience)
	f.apply(late)
	f.left([]string{"k14.halt active"}, []string{eventHalted})

	first := f.order(anna, Tool, "crm/update")
	f.now = f.now.Add(Patience + time.Second)
	f.order(anna, Tool, "crm/delete")
	f.apply(late)
	f.now = f.now.Add(Patience)
	f.apply(late)
	entries := f.left(
		[]string{"k14.journal.gap", "k14.halt active", "k14.halt active"}, []string{eventHalted, eventHalted})
	mark := entries[0].Gap
	if !mark.From.Equal(first.Created.Time) || !mark.To.Equal(f.now) || mark.Entries != 1 {
		t.Errorf("mark %+v", mark)
	}
}

// Roles are what K03 has allowed; a denial and time end them.
func TestRoles(t *testing.T) {
	f := newFixture(t)
	known := func(scope Scope, want bool) {
		t.Helper()
		if _, found := f.book.Role(anna, "sales", scope); found != want {
			t.Errorf("role for %s known: %v", scope, found)
		}
	}
	f.order(anna, Tool, "mail/send")
	known(Tool, true)
	known(Agent, false)
	if _, found := f.book.Role(anna, "public", Tool); found {
		t.Error("the role counts in another area")
	}

	f.apply(Command{Roles: &Roles{
		Person: anna, Area: "sales", Decision: wire.NewID(), Allowed: []Scope{Agent, Task}, Denied: []Scope{Tool},
	}})
	known(Tool, false)
	known(Agent, true)

	f.order(anna, Area, "public")
	known(Area, false)
	f.order(anna, Area, "sales")
	known(Area, true)

	remembered := newOrder(anna, Tool, "mail/send")
	remembered.Cause.Authority = ByRole
	f.halted(f.apply(Command{Order: &remembered}))
	known(Tool, false)

	f.later(roleLife)
	known(Agent, false)
}
