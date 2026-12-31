// Tests of a session without its plan: start, waiting, time and end.

package session_test

import (
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	ticket = "a ticket that only the sandbox has"
	work   = 30 * time.Minute
	wait   = 24 * time.Hour
	quiet  = 30 * time.Second
)

var (
	start = time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)
	key   = session.Key{Public: "public", Thumbprint: "of the sandbox"}
)

// basis returns what an ordinary session of a person starts with, changed as the test wants it.
func basis(changes ...func(*session.Basis)) session.Basis {
	made := session.Basis{
		ID: wire.NewID(), Run: wire.NewID(), Mode: session.Interactive, Area: "sales",
		Purpose: "act-on-behalf", Input: session.Input{Text: wire.NewID(), Voice: session.OfPerson},
		Mandate: session.Mandate{Kind: session.UserRequest},
		Scopes:  []string{"read:knowledge", "write:calendar/self"},
		Classes: []string{"public", "internal", "confidential"},
		Profile: []marks.Mark{marks.Sensitive, marks.External},
		Limits: session.Limits{
			Steps: 10, Cost: 2_000_000,
			Work: wire.Duration(work), Wait: wire.Duration(wait), Silence: wire.Duration(quiet),
		},
	}
	for _, change := range changes {
		change(&made)
	}
	return made
}

// unattended changes a session into the one of a trigger.
func unattended(basis *session.Basis) {
	basis.Mode, basis.Mandate = session.Triggered, session.Mandate{Kind: session.StandingOrder}
}

// front changes a session into the one of somebody who calls.
func front(basis *session.Basis) {
	basis.Front, basis.Mandate = true, session.Mandate{Kind: session.AgentRequest}
	basis.Profile = []marks.Mark{marks.Untrusted, marks.External}
}

// starting returns a session whose sandbox is under way.
func starting(t *testing.T, changes ...func(*session.Basis)) *session.Session {
	t.Helper()
	made, err := session.New(basis(changes...), marks.Set{}, start)
	if err != nil {
		t.Fatal(err)
	}
	made.Room = session.Room{Place: "place", Ticket: wire.SHA256([]byte(ticket))}
	return made
}

// running returns a session that has begun its work at the start time; its right lasts an hour.
func running(t *testing.T, changes ...func(*session.Basis)) *session.Session {
	t.Helper()
	made := starting(t, changes...)
	right := session.Right{
		Runtime: wire.NewID(), Grant: wire.NewID(), Run: made.Run,
		Autonomy: "supervised", Ends: start.Add(time.Hour),
	}
	must(t, made.Open(ticket, key, start))
	must(t, made.Allow(right, start))
	must(t, made.Work(start))
	made.Take()
	return made
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestASessionStartsWithItsMarks(t *testing.T) {
	outside := marks.Set{Untrusted: true}
	made, err := session.New(basis(front), outside, start)
	if err != nil || made.Marks != outside || made.State != session.Starting {
		t.Errorf("%+v, %v", made, err)
	}
	var refusal *marks.Refusal
	_, err = session.New(basis(), outside, start)
	if !errors.As(err, &refusal) || refusal.Mark != marks.Untrusted {
		t.Errorf("a mark that the agent must not have: %v", err)
	}
	three := basis(func(basis *session.Basis) {
		basis.Profile = []marks.Mark{marks.Untrusted, marks.Sensitive, marks.External}
	})
	if _, err = session.New(three, marks.Set{}, start); !errors.Is(err, marks.ErrProfile) {
		t.Errorf("a profile with all marks: %v", err)
	}
}

func TestATicketOpensForOneKey(t *testing.T) {
	made := starting(t)
	if err := made.Open("another ticket", key, start); !errors.Is(err, session.ErrTicket) || made.Room.Used {
		t.Errorf("a wrong ticket: %v", err)
	}
	must(t, made.Open(ticket, key, start))
	must(t, made.Open(ticket, key, start.Add(time.Second)))
	thief := session.Key{Public: "public", Thumbprint: "of somebody else"}
	if err := made.Open(ticket, thief, start); !errors.Is(err, session.ErrStolen) || made.Room.Key != key {
		t.Errorf("another key: %v", err)
	}
	made.End(session.Failed, start)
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
	if writes := made.Take(); !slices.Equal(writes.Facts, []session.Fact{session.Began}) {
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
	silent := starting(t)
	if due, reason := silent.Due(); !due.Equal(start.Add(quiet)) || reason != session.Failed {
		t.Errorf("a sandbox that does not come: %s, %s", due, reason)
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

func TestSomeSessionsHaveNobodyToTalkTo(t *testing.T) {
	for name, change := range map[string]func(*session.Basis){
		"trigger":  unattended,
		"workflow": func(basis *session.Basis) { basis.Mode = session.Workflow },
		"request":  func(basis *session.Basis) { basis.Mandate.Kind = session.AgentRequest },
	} {
		made := running(t, change)
		if err := made.Ask(wire.NewID(), start); !errors.Is(err, session.ErrNobody) {
			t.Errorf("%s asks: %v", name, err)
		}
		if err := made.Hear(wire.NewID(), start); !errors.Is(err, session.ErrNobody) {
			t.Errorf("%s hears: %v", name, err)
		}
	}
	verify := session.Signals{Verification: true}
	if err := running(t).Signal(verify, start); !errors.Is(err, session.ErrNobody) {
		t.Errorf("a signal of a session with a person: %v", err)
	}
	called := running(t, front)
	must(t, called.Signal(session.Signals{Handover: &session.Handover{Reason: "complaint"}}, start))
	if called.Signals.Handover == nil {
		t.Error("the signal is lost")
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
	if err := made.Release(start); !errors.Is(err, session.ErrEnded) || made.EndReason != session.FeatureOff {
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
		if !slices.Equal(kinds, want) || !slices.Equal(writes.Facts, []session.Fact{session.Over}) {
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

func TestTheProgramHandsInItsAnswer(t *testing.T) {
	answer := session.Answer{Text: wire.NewID(), Hash: wire.SHA256([]byte("the answer"))}
	if err := starting(t).Finish(session.Done, answer, start); !errors.Is(err, session.ErrBusy) {
		t.Errorf("before it has begun: %v", err)
	}
	made := running(t)
	must(t, made.Hold(start, start.Add(time.Minute)))
	if err := made.Finish(session.Done, answer, start); !errors.Is(err, session.ErrBusy) {
		t.Errorf("in a call: %v", err)
	}
	must(t, made.Release(start))
	must(t, made.Finish(session.Done, answer, start.Add(work)))
	if made.Answer != answer || made.EndReason != session.Done {
		t.Errorf("%+v, %s", made.Answer, made.EndReason)
	}
	if err := made.Finish(session.Failed, answer, start); !errors.Is(err, session.ErrEnded) {
		t.Errorf("twice: %v", err)
	}
}

func TestNothingBeginsAfterTheTime(t *testing.T) {
	made := running(t)
	if err := made.Hold(start.Add(work), start.Add(work)); !errors.Is(err, session.ErrUsedUp) {
		t.Errorf("%v", err)
	}
	made.End(session.Timeout, start)
	for name, call := range map[string]func() error{
		"allow": func() error { return made.Allow(session.Right{}, start) },
		"work":  func() error { return made.Work(start) },
		"sign":  func() error { return made.Sign(true, start) },
		"ask":   func() error { return made.Ask(wire.NewID(), start) },
		"hear":  func() error { return made.Hear(wire.NewID(), start) },
		"hold":  func() error { return made.Hold(start, start) },
	} {
		if err := call(); !errors.Is(err, session.ErrEnded) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASessionSurvivesItsWriting(t *testing.T) {
	made := running(t)
	made.Pending = []wire.ID{wire.NewID()}
	must(t, made.Hold(start, start.Add(time.Minute)))
	text, err := json.Marshal(made)
	must(t, err)
	var read session.Session
	must(t, json.Unmarshal(text, &read))
	if !reflect.DeepEqual(made, &read) {
		t.Errorf("%+v\nbecame\n%+v", made, &read)
	}
}
