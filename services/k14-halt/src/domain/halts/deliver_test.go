package halts

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// What has arrived leaves the book, together with everything before it.
func TestSent(t *testing.T) {
	f := newFixture(t)
	f.order(anna, Tool, "mail-gateway")
	f.order(anna, Tool, "crm-gateway")
	f.order(anna, Tool, "crm-delete")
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

// When the first entry had to wait too long, a mark stands before all that wait. A mark that does not
// arrive in time either is replaced.
func TestLate(t *testing.T) {
	f := newFixture(t)
	late := Command{Late: new(origin())}
	f.apply(late)
	f.order(anna, Tool, "mail-gateway")
	f.now = f.now.Add(Patience)
	f.apply(late)
	f.left([]string{"k14.halt active"}, []string{eventHalted})

	from := f.order(anna, Tool, "crm-gateway").Created
	f.now = f.now.Add(Patience + time.Second)
	f.order(anna, Tool, "crm-delete")
	to := f.now
	f.apply(late)
	f.now = f.now.Add(Patience)
	f.apply(late)
	f.marked(from, to, 2)
	f.now = f.now.Add(time.Second)
	f.order(anna, Tool, "file-gateway")
	f.apply(late)
	f.marked(from, f.now, 3)
	f.left([]string{"k14.journal.gap", "k14.halt active", "k14.halt active", "k14.halt active"},
		[]string{eventHalted, eventHalted, eventHalted})
}

// Every entry that came late is behind one mark that has arrived, however long it takes itself.
func TestLateOnce(t *testing.T) {
	f := newFixture(t)
	late := Command{Late: new(origin())}
	arrived := func() { f.apply(Command{Sent: &Sent{Entry: f.book.Journal[0].Key}}) }
	f.order(anna, Tool, "mail-gateway")
	f.now = f.now.Add(time.Hour)
	f.apply(late)
	arrived()
	from := f.order(anna, Tool, "crm-gateway").Created
	f.now = f.now.Add(time.Hour)
	f.apply(late)
	f.waits("k14.halt active", "k14.halt active")
	arrived()
	f.apply(late)
	f.marked(from, f.now, 1)
	f.waits("k14.journal.gap", "k14.halt active")
}

// waits checks what waits for K13.
func (f *fixture) waits(changes ...string) {
	f.Helper()
	if found, _ := f.waiting(); !slices.Equal(found, changes) {
		f.Errorf("journal %q, want %q", found, changes)
	}
}

// marked checks the mark that stands before the entries.
func (f *fixture) marked(from wire.Timestamp, to time.Time, entries int) {
	f.Helper()
	first := f.book.Journal[0]
	if first.Principal != Itself || first.Gap == nil || !first.Gap.From.Equal(from.Time) ||
		!first.Gap.To.Equal(to) || first.Gap.Entries != entries {
		f.Errorf("first entry %+v with the mark %+v", first, first.Gap)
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
	f.order(anna, Tool, "mail-gateway")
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

	remembered := newOrder(anna, Tool, "mail-gateway")
	remembered.Cause.Authority = ByRole
	f.halted(f.apply(Command{Order: &remembered}))
	known(Tool, false)

	f.later(roleLife)
	known(Agent, false)
}
