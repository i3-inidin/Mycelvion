// Tests of what a session is and how it is written down.

package session_test

import (
	"encoding/json/v2"
	"errors"
	"reflect"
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
	made := planned(t, write)
	made.Lost = []session.Object{read.Object}
	run(t, made, 1, session.Outcome{Verdict: session.StepFailed, Failure: failure})
	run(t, made, 1, session.Outcome{Verdict: session.StepGoesOn, Declaration: wire.NewID()})
	must(t, enter(made, use(made, 1)))
	made.Take()
	text, err := json.Marshal(made)
	must(t, err)
	var read session.Session
	must(t, json.Unmarshal(text, &read))
	if !reflect.DeepEqual(made, &read) {
		t.Errorf("%+v\nbecame\n%+v", made, &read)
	}
}
