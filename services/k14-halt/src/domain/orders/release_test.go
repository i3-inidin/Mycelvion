package orders

import (
	"encoding/json/v2"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

const words = "the offers are corrected"

// release lets a person agree to the end of a halt as it is now.
func (f *fixture) release(person wire.Pseudonym, id wire.ID, minutes int) (halts.Halt, error) {
	f.Helper()
	halt, _ := f.ledger.book.Halt(id)
	return f.releaseSeen(person, halt, minutes)
}

// releaseSeen lets a person agree to the end of a halt as they have seen it.
func (f *fixture) releaseSeen(person wire.Pseudonym, halt halts.Halt, minutes int) (halts.Halt, error) {
	f.Helper()
	ctx, call := f.call(person)
	return f.Release(ctx, call, halt.ID, Consent{Revision: halt.Revision, Justification: words, Minutes: minutes})
}

// statement returns what K18 has signed last, with a number of consents.
func (f *fixture) statement(consents int) statement {
	f.Helper()
	var text statement
	err := json.Unmarshal(f.signer.signed, &text, json.RejectUnknownMembers(true))
	if err != nil || len(text.Approvals) != consents {
		f.Fatalf("signed %s, %v", f.signer.signed, err)
	}
	return text
}

// A release needs a decision of K03 and the signature of K18; without one of them the halt stays.
func TestNoRelease(t *testing.T) {
	f := newFixture(t)
	id := f.halted(anna, halts.Tool, "mail-gateway").ID
	f.allow(func(person wire.Pseudonym, question Question) bool {
		return person == anna && question.Action == ToRelease
	})
	_, err := f.release(bert, id, 0)
	f.refused("a person without the right", err, true)
	f.rules.fault = errAway
	_, err = f.release(anna, id, 0)
	f.fails("a remembered role releases nothing", err, errAway)
	f.rules.fault, f.signer.fault = nil, errAway
	_, err = f.release(anna, id, 0)
	f.fails("without K18", err, errAway)
	if halt, _ := f.ledger.book.Halt(id); halt.State != halts.Active || halt.Release != nil {
		t.Errorf("halt %+v", halt)
	}
}

// What K18 signs says which halt ends, where, and who agreed to what. The entry refers to it.
func TestRelease(t *testing.T) {
	f := newFixture(t)
	ordered := f.halted(anna, halts.Tool, "mail-gateway")
	id := ordered.ID
	halt, err := f.release(anna, id, 0)
	if err != nil || halt.State != halts.Observation || halt.Release.ObservationMinutes != 15 ||
		halt.Release.Statement != nil {
		t.Fatalf("halt %+v, %v", halt, err)
	}
	agreed := halt.Release.Approvals[0].Approved
	want := statement{
		Type: statementType, Installation: "test", Halt: id, Revision: ordered.Revision,
		Scope: halts.Tool, Target: "mail-gateway", Effect: halts.Stop,
		Approvals:          []signed{{anna, wire.SHA256([]byte(words)), agreed}},
		ObservationMinutes: 15, Issued: agreed,
	}
	if text := f.statement(1); !reflect.DeepEqual(text, want) {
		t.Errorf("signed %s", f.signer.signed)
	}
	if entry := f.ledger.last().Release; entry.StatementHash != wire.SHA256(f.signer.signed) ||
		entry.Decision != f.rules.last {
		t.Errorf("entry %+v", entry)
	}
	ctx, call := f.call(anna)
	if whole, err := f.Get(ctx, call, id); err != nil || whole.Release.Statement == nil {
		t.Errorf("the halt has no signed release: %+v, %v", whole.Release, err)
	}
	_, err = f.release(anna, id, 0)
	f.fails("a halt in observation", err, halts.WrongState)
}

// Two people release the installation. The signature covers both, and the longer observation counts.
func TestReleaseOfTheInstallation(t *testing.T) {
	f := newFixture(t)
	id := f.halted(anna, halts.Installation, "").ID
	f.halted(bert, halts.Installation, "")
	first, err := f.release(anna, id, 90)
	if err != nil || first.State != halts.Active || len(first.Release.Approvals) != 1 || f.signer.signed != nil {
		t.Fatalf("halt %+v, %v", first, err)
	}
	_, err = f.release(anna, id, 0)
	f.fails("the same person", err, halts.SamePerson)
	second, err := f.release(cleo, id, 0)
	if err != nil || second.State != halts.Observation || second.Release.ObservationMinutes != 90 {
		t.Fatalf("halt %+v, %v", second, err)
	}
	want := Question{ToRelease, Subject{halts.Installation, ""}, true}
	if asked := f.rules.asked[len(f.rules.asked)-1]; asked != want {
		t.Errorf("K03 was asked %+v", asked)
	}
	text := f.statement(2)
	if text.Approvals[0].Author != anna || text.Approvals[1].Author != cleo || text.ObservationMinutes != 90 {
		t.Errorf("signed %s", f.signer.signed)
	}
}

// Nobody releases a halt that has come back since they looked at it, and K18 signs nothing for them.
func TestReleaseOfWhatHasComeBack(t *testing.T) {
	f := newFixture(t)
	page := f.halted(anna, halts.Tool, "mail-gateway")
	if _, err := f.releaseSeen(anna, page, 0); err != nil {
		t.Fatal(err)
	}
	f.halted(bert, halts.Tool, "mail-gateway")
	f.signer.signed = nil
	_, err := f.releaseSeen(anna, page, 0)
	f.fails("a halt that has come back", err, halts.Changed)
	if halt, _ := f.ledger.book.Halt(page.ID); halt.State != halts.Active || f.signer.signed != nil {
		t.Errorf("halt %+v, signed %s", halt, f.signer.signed)
	}
}

// Two people agree in the same moment, and neither has seen the other. Only one consent counts; the other person
// looks again and agrees to what is there now.
func TestReleaseInTheSameMoment(t *testing.T) {
	f := newFixture(t)
	f.halted(anna, halts.Installation, "")
	page := f.halted(bert, halts.Installation, "")
	agreed := false
	f.allow(func(person wire.Pseudonym, _ Question) bool {
		if person == bert && !agreed { // while K03 decides about the one, the other agrees
			agreed = true
			if _, err := f.releaseSeen(anna, page, 0); err != nil {
				t.Error(err)
			}
		}
		return true
	})
	_, err := f.releaseSeen(bert, page, 0)
	f.fails("a consent without having seen the other one", err, halts.Changed)
	if f.signer.signed != nil {
		t.Errorf("signed %s", f.signer.signed)
	}
	halt, err := f.release(bert, page.ID, 0)
	if err != nil || halt.State != halts.Observation {
		t.Fatalf("halt %+v, %v", halt, err)
	}
	if text := f.statement(2); text.Approvals[0].Author != anna || text.Approvals[1].Author != bert {
		t.Errorf("signed %s", f.signer.signed)
	}
}

// The operator sets how long a halt is observed; the installation has its own time.
func TestObservationTime(t *testing.T) {
	f := newFixture(t)
	id := f.halted(anna, halts.Installation, "").ID
	f.halted(bert, halts.Installation, "")
	if _, err := f.release(anna, id, 0); err != nil {
		t.Fatal(err)
	}
	halt, err := f.release(bert, id, 5)
	if err != nil || halt.Release.ObservationMinutes != 60 || time.Until(halt.ObservationUntil.Time) < 59*time.Minute {
		t.Errorf("halt %+v, %v", halt, err)
	}
}

// What K14 has halted by itself ends by itself.
func TestSystemHalt(t *testing.T) {
	f := newFixture(t)
	f.ledger.apply(halts.Command{Signal: &halts.Signal{
		ID: wire.NewID(), Reason: halts.EvidenceMissing, Effect: halts.Stop, Missing: true,
	}})
	id := f.ledger.book.Halts("", 1)[0].ID
	_, err := f.release(anna, id, 0)
	f.fails("release", err, halts.WrongState)
	ctx, call := f.call(anna)
	_, err = f.Confirm(ctx, call, id, 1)
	f.fails("confirm", err, halts.WrongState)
}
