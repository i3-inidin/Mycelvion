// Tests of the life of a session: how it is opened, waits, and ends.

package session_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestATicketOpensForOneKey(t *testing.T) {
	made := starting(t)
	if err := made.Open("another ticket", key, start); !errors.Is(err, session.ErrTicket) || made.Room.Used {
		t.Errorf("a wrong ticket: %v", err)
	}
	must(t, made.Open(ticket, key, start))
	must(t, made.Open(ticket, key, start.Add(time.Second)))
	thief := session.Key{Public: "public", Thumbprint: "of somebody else"}
	err := made.Open(ticket, thief, start)
	if !errors.Is(err, session.ErrStolen) || !session.Stays(err) || made.State != session.Ended {
		t.Errorf("another key: %s, %v", made.State, err)
	}
	if err := made.Open(ticket, key, start); !errors.Is(err, session.ErrEnded) {
		t.Errorf("after the end: %v", err)
	}
}

func TestTheTimeForWorkBeginsWithTheBrief(t *testing.T) {
	made := starting(t)
	later := start.Add(20 * time.Second)
	for range 2 {
		must(t, made.Work(later))
	}
	if made.State != session.Running || !made.Ends.Equal(later.Add(work)) {
		t.Errorf("%s until %s", made.State, made.Ends)
	}
	if writes := made.Take(); !slices.Equal(writes.Facts, []session.Fact{{Change: session.Began}}) {
		t.Errorf("%+v", writes)
	}
}

func TestASessionEndsByItself(t *testing.T) {
	asked := func(made *session.Session) { _ = made.Ask(wire.NewID(), start) }
	referred := func(made *session.Session) {
		made.Pending = []wire.ID{wire.NewID()}
		_ = made.Sign(true, start)
	}
	calling := func(made *session.Session) { _ = made.Hold(start, start.Add(3*time.Minute)) }
	for name, test := range map[string]struct {
		change func(*session.Basis)
		before func(*session.Session)
		quiet  bool
		after  time.Duration
		reason session.Reason
	}{
		"no sign of the program":     {quiet: true, after: quiet, reason: session.Failed},
		"nobody says how a call was": {before: calling, after: 3 * time.Minute, reason: session.Failed},
		"no time left for work":      {after: work, reason: session.Timeout},
		"no answer of the person":    {before: asked, after: wait, reason: session.Timeout},
		"no word in a call":          {change: front, before: asked, after: work, reason: session.Timeout},
		"no decision in the time":    {before: referred, after: wait, reason: session.Timeout},
		"no right without a person": {
			change: unattended, before: referred, after: time.Hour, reason: session.Timeout,
		},
	} {
		t.Run(name, func(t *testing.T) {
			changes := []func(*session.Basis){}
			if test.change != nil {
				changes = append(changes, test.change)
			}
			made := running(t, changes...)
			if test.before != nil {
				test.before(made)
			}
			if !test.quiet {
				made.Seen = start.Add(48 * time.Hour)
			}
			end := start.Add(test.after)
			if made.EndIfDue(end.Add(-time.Nanosecond)) {
				t.Fatalf("too early: %s", made.EndReason)
			}
			if !made.EndIfDue(end) || made.EndReason != test.reason || made.State != session.Ended {
				t.Errorf("%s, %s", made.State, made.EndReason)
			}
			if made.EndIfDue(end) {
				t.Error("it has ended twice")
			}
		})
	}
}

func TestASessionThatDidNotStartSaysWhy(t *testing.T) {
	silent := starting(t)
	if silent.EndIfDue(start.Add(quiet-1)) || !silent.EndIfDue(start.Add(quiet)) {
		t.Errorf("a sandbox that does not come: %s", silent.State)
	}
	if silent.EndReason != session.Failed || silent.Fault != "unavailable.sandbox" ||
		silent.Error != "k06.unavailable.sandbox" {
		t.Errorf("%s, %s, %s", silent.EndReason, silent.Fault, silent.Error)
	}
	refused := starting(t)
	refused.Fail("forbidden.delegation", start)
	begun := running(t)
	begun.Fail("forbidden.delegation", start)
	if refused.Fault != "forbidden.delegation" || begun.Fault != "" || begun.EndReason != session.Failed {
		t.Errorf("%q, %q", refused.Fault, begun.Fault)
	}
}

func TestTheTimeOfWaitingDoesNotCount(t *testing.T) {
	begun, answered := start.Add(10*time.Minute), start.Add(40*time.Minute)
	for name, test := range map[string]struct {
		change []func(*session.Basis)
		voice  session.Voice
		ends   time.Time
	}{
		"the person": {voice: session.OfPerson, ends: start.Add(work + 30*time.Minute)},
		"somebody from outside": {
			change: []func(*session.Basis){front}, voice: session.OfOutside, ends: start.Add(work),
		},
	} {
		t.Run(name, func(t *testing.T) {
			made := running(t, test.change...)
			question, words := wire.NewID(), wire.NewID()
			must(t, made.Ask(question, begun))
			if made.State != session.Waiting || made.Question != question {
				t.Fatalf("%s, %s", made.State, made.Question)
			}
			if err := made.Hold(begun, answered); !errors.Is(err, session.ErrBusy) {
				t.Errorf("a call of a session that waits: %v", err)
			}
			must(t, made.Hear(words, answered))
			if made.State != session.Running || !made.Ends.Equal(test.ends) || made.Question != "" {
				t.Errorf("%s until %s", made.State, made.Ends)
			}
			writes := made.Take()
			told := session.News{Number: 1, Text: words, Voice: test.voice}
			if len(writes.News) != 1 || writes.News[0] != told {
				t.Errorf("%+v", writes.News)
			}
			if len(writes.Steps) != 1 || writes.Steps[0].Kind != session.Message || writes.Steps[0].Number != 1 {
				t.Errorf("%+v", writes.Steps)
			}
		})
	}
}

func TestADecisionLetsTheSessionGoOn(t *testing.T) {
	made := running(t)
	first, second := wire.NewID(), wire.NewID()
	made.Pending = []wire.ID{first, second}
	must(t, made.Sign(false, start))
	if made.State != session.Running {
		t.Errorf("a program that has more to do: %s", made.State)
	}
	must(t, made.Sign(true, start))
	if made.State != session.Waiting {
		t.Errorf("a program that rests: %s", made.State)
	}
	later := start.Add(5 * time.Minute)
	yes := session.Decision{State: "confirmed", Expires: later.Add(15 * time.Minute)}
	if made.Decide(wire.NewID(), yes, later) || made.State != session.Waiting {
		t.Error("the decision about something else counts")
	}
	if !made.Decide(first, yes, later) || made.State != session.Running {
		t.Errorf("%s", made.State)
	}
	if !slices.Equal(made.Pending, []wire.ID{second}) {
		t.Errorf("%v", made.Pending)
	}
	news := made.Take().News
	if len(news) != 1 || news[0].Declaration != first || news[0].Decision != yes {
		t.Errorf("%+v", news)
	}
}

func TestAPersonWhoComesBackBringsANewRight(t *testing.T) {
	made := running(t)
	declaration, old := wire.NewID(), made.Right
	made.Pending = []wire.ID{declaration}
	must(t, made.Sign(true, start))
	later := start.Add(3 * time.Hour)
	must(t, made.Sign(true, later))
	yes := session.Decision{State: "confirmed"}
	if !made.Decide(declaration, yes, later) || made.State != session.Waiting {
		t.Fatalf("it goes on without a right: %s", made.State)
	}
	made.Take()
	text, next := wire.NewID(), wire.SHA256([]byte("another ticket"))
	must(t, made.Reopen(next, text, later))
	if err := made.Reopen(next, text, later); !errors.Is(err, session.ErrBusy) {
		t.Errorf("twice at a time: %v", err)
	}
	writes := made.Take()
	want := []session.Closing{
		{Kind: session.GrantOpen, Name: string(old.Grant)},
		{Kind: session.RuntimeOpen, Name: string(old.Runtime), Outcome: "stopped"},
	}
	if !slices.Equal(writes.Closings, want) || writes.News[0].Ticket != text || made.Room.Key != key {
		t.Errorf("%+v, key %+v", writes, made.Room.Key)
	}
	must(t, made.Open("another ticket", session.Key{Thumbprint: "new"}, later))
	must(t, made.Allow(session.Right{Runtime: wire.NewID(), Ends: later.Add(time.Hour)}, later))
	must(t, made.Hear(wire.NewID(), later))
	if made.State != session.Running || !made.Ends.Equal(start.Add(work+3*time.Hour)) {
		t.Errorf("%s until %s", made.State, made.Ends)
	}
	for name, change := range map[string]func(*session.Basis){
		"a front session": front, "a trigger": unattended,
		"a delegation for one time": func(basis *session.Basis) { basis.Once = true },
	} {
		other := running(t, change)
		other.State = session.Waiting
		if other.NeedsRight(later) {
			t.Errorf("%s could get a new right", name)
		}
	}
}

func TestASessionLeavesAfterItsCall(t *testing.T) {
	made := running(t)
	must(t, made.Hold(start, start.Add(time.Minute)))
	made.Leave(session.FeatureOff, start)
	if made.State != session.Running {
		t.Fatalf("%s", made.State)
	}
	if err := made.Hear(wire.NewID(), start); !errors.Is(err, session.ErrEnded) {
		t.Errorf("a session that leaves still listens: %v", err)
	}
	err := made.Release(start)
	if !errors.Is(err, session.ErrEnded) || !session.Stays(err) || made.EndReason != session.FeatureOff {
		t.Errorf("%s, %v", made.EndReason, err)
	}
	idle := running(t)
	idle.Leave(session.Revoked, start)
	idle.Leave(session.FeatureOff, start)
	if idle.EndReason != session.Revoked {
		t.Errorf("%s", idle.EndReason)
	}
}

func TestTheEndClosesWhatIsOpen(t *testing.T) {
	declaration := wire.NewID()
	for _, reason := range []session.Reason{session.Done, session.Killed} {
		made := running(t)
		made.Pending = []wire.ID{declaration}
		must(t, made.Hold(start, start.Add(time.Minute)))
		made.End(reason, start)
		made.End(session.Stopped, start)
		writes := made.Take()
		kinds := make([]session.ClosingKind, len(writes.Closings))
		for index, closing := range writes.Closings {
			kinds[index] = closing.Kind
		}
		want := []session.ClosingKind{
			session.DeclarationOpen, session.GrantOpen, session.RuntimeOpen, session.SandboxOpen,
		}
		if reason == session.Killed {
			want = []session.ClosingKind{
				session.SandboxOpen, session.DeclarationOpen, session.GrantOpen, session.RuntimeOpen,
			}
		}
		if !slices.Equal(kinds, want) || !slices.Equal(writes.Facts, []session.Fact{{Change: session.Over}}) {
			t.Errorf("%s: %v, %v", reason, kinds, writes.Facts)
		}
		if made.EndReason != reason || made.Call != nil || len(made.Take().Closings) != 0 {
			t.Errorf("%+v", made)
		}
		if err := made.Release(start); !errors.Is(err, session.ErrEnded) {
			t.Errorf("the result of a call after the end: %v", err)
		}
	}
}

func TestASandboxThatComesAfterTheEndHasToGo(t *testing.T) {
	made, later := starting(t), start.Add(time.Second)
	made.Claimed(later)
	if made.Seen != later || len(made.Take().Closings) != 0 {
		t.Errorf("%+v", made)
	}
	made.End(session.Stopped, later)
	closed := made.Take().Closings
	made.Claimed(later)
	again := made.Take()
	if len(again.Facts) != 0 || len(again.Closings) != 1 || again.Closings[0] != closed[len(closed)-1] {
		t.Errorf("%+v, then %+v", closed, again)
	}
}
