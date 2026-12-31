// Tests of what becomes of kept answers when nobody can cite any more what they rest on (I-09, K05 LLD 3.4).

package main

import (
	"encoding/json/v2"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// both lets a model say one thing for each of the first two passages.
func both(order standin.Order) standin.Reply { return standin.Claims(order.Repeat(2)...) }

// quick lets the unit ask for deletions all the time.
var quick = map[string]string{"DELETION_PAUSE": "100ms"}

// comparing lets it also compare its answers with K09 all the time.
var comparing = map[string]string{"DELETION_PAUSE": "100ms", "COMPARISON_PAUSE": "100ms"}

// kept returns the only answer in a conversation of anna.
func (s *stage) kept(id wire.ID) answers.Answer {
	s.t.Helper()
	var found struct {
		Turns []answers.Answer `json:"turns"`
	}
	if _, code := s.call(anna, "getConversation", about(id), &found); code != "" || len(found.Turns) != 1 {
		s.t.Fatalf("the conversation has %d answers, %s", len(found.Turns), code)
	}
	return found.Turns[0]
}

// loses waits until an answer has lost a claim.
func (s *stage) loses(id wire.ID) {
	s.t.Helper()
	s.wait("the end of a claim", func() bool { return s.kept(id).RemovedClaims == 1 })
}

// proves checks the last entry about a conversation: a claim went because of a source.
func (s *stage) proves(id, source wire.ID, reason string) {
	s.t.Helper()
	fields := s.written("k05.conversation", "")
	if fields["conversation"] != string(id) || fields["change"] != "claims_removed" || fields["claims"] != 1.0 ||
		fields["reason"] != reason || fields["original"] != string(source) {
		s.t.Errorf("the entry says %v", fields)
	}
}

func TestAClaimGoesWithItsOriginal(t *testing.T) {
	t.Parallel()
	stage := startWith(t, quick)
	train, early := standin.Original("Take the train."), standin.Original("Book early.")
	stage.knowledge.Release(train, early)
	stage.models.Set(standin.Draft, both)
	_, id := stage.ask("", question)
	stage.execute("CREATE TABLE backup AS SELECT * FROM turn")
	stage.knowledge.Delete(wire.NewID(), wire.NewID(), train.Anchor.Object)
	stage.loses(id)
	left := stage.kept(id)
	if len(left.Claims) != 1 || left.Claims[0].Text != "Book early." || left.Question != question {
		t.Errorf("the answer is %+v", left)
	}
	stage.proves(id, train.Anchor.Object, "source_deleted")
	// A restored database has the claim again, and an older number.
	stage.restart("DELETE FROM turn", "INSERT INTO turn SELECT * FROM backup", "DELETE FROM deleted",
		"UPDATE deletion_log SET reached = 1")
	stage.loses(id)
}

func TestWithoutK09AClaimStaysUntilItAnswers(t *testing.T) {
	t.Parallel()
	stage := startWith(t, quick)
	train := standin.Original("Take the train.")
	stage.knowledge.Release(train)
	_, id := stage.ask("", question)
	stage.knowledge.Fail("halted.provider")
	stage.knowledge.Delete(train.Anchor.Object)
	stage.wait("a notice", func() bool { return stage.notice("deletions of K09") != nil })
	if left := stage.kept(id); left.RemovedClaims != 0 {
		t.Errorf("without a deletion there is %+v", left)
	}
	stage.knowledge.Fail("")
	stage.loses(id)
	stage.wait("the end of the notice", func() bool { return stage.notice("deletions of K09") == nil })
}

// invalidates lets K09 say that something derived from an original is not valid any more.
func (o *office) invalidates(kind string, derivative wire.ID) {
	o.t.Helper()
	o.says(knowledge.Derivatives, "k09.derivative.invalidated", map[string]any{
		"derivative": derivative, "kind": kind, "cause": wire.NewID(),
	})
}

// changes lets K09 say which status a statement has now.
func (o *office) changes(statement wire.ID, status string) {
	o.t.Helper()
	o.says(knowledge.Statements, "k09.statement.changed", map[string]any{"statement": statement, "status": status})
}

// says lets K09 publish an event.
func (o *office) says(subject, kind string, data map[string]any) {
	o.t.Helper()
	data["evidence"] = wire.EvidenceRef{Sequence: 3, Hash: wire.SHA256([]byte("change"))}
	event, err := events.New(knowledge.Events, "test/k09-ingest", wire.NewID(), kind, data)
	if err != nil {
		o.t.Fatal(err)
	}
	text, err := json.Marshal(event)
	if err != nil {
		o.t.Fatal(err)
	}
	stream := o.carrier.Connect(o.t, "k09-ingest")
	if _, err := stream.Publish(o.t.Context(), subject, text); err != nil {
		o.t.Fatal(err)
	}
}

// An answer cites a statement by its own ID, so the original that is deleted does not lead to it. The unit gets
// no events here, only the deletion log.
func TestALostEventAboutAStatementIsMadeGood(t *testing.T) {
	t.Parallel()
	stage := startWith(t, quick)
	statement := standin.Kept("reviewed", "Book early.")
	stage.knowledge.Release(standin.Original("Take the train."), statement)
	stage.models.Set(standin.Draft, both)
	_, id := stage.ask("", question)
	stage.knowledge.DeleteWith(wire.NewID(), wire.NewID(), statement.Statement.ID)
	stage.loses(id)
	if left := stage.kept(id); len(left.Claims) != 1 || left.Claims[0].Text != "Take the train." {
		t.Errorf("the answer is %+v", left)
	}
	stage.proves(id, statement.Statement.ID, "source_deleted")
}

// No event and no deletion says anything here, as if they were lost.
func TestWhatNobodyHasSaidIsFoundByComparing(t *testing.T) {
	t.Parallel()
	stage := startWith(t, comparing)
	train, statement := standin.Original("Take the train."), standin.Kept("reviewed", "Book early.")
	stage.knowledge.Release(train, statement)
	stage.models.Set(standin.Draft, both)
	_, id := stage.ask("", question)
	stage.knowledge.Stand("ended", statement.Statement.ID)
	stage.loses(id)
	stage.proves(id, statement.Statement.ID, "statement_ended")

	compared := func() bool { return stage.notice("comparison with K09") == nil }
	stage.knowledge.Fail("halted.provider")
	stage.wait("a notice", func() bool { return !compared() })
	stage.knowledge.Stand("deleted", train.Anchor.Object)
	if left := stage.kept(id); left.RemovedClaims != 1 {
		t.Errorf("without an answer of K09 there is %+v", left)
	}
	stage.knowledge.Fail("")
	stage.wait("the end of the last claim", func() bool { return stage.kept(id).RemovedClaims == 2 })
	stage.proves(id, train.Anchor.Object, "source_deleted")
	stage.wait("the end of the notice", compared)
}

// A second person has rejected one of two statements, and has raised the other one.
func TestAClaimGoesWithARejectedStatement(t *testing.T) {
	t.Parallel()
	o := opens(t)
	raised, rejected := standin.Kept("reviewed", "Take the train."), standin.Kept("reviewed", "Book early.")
	o.knowledge.Find(func(standin.Search) standin.Hits {
		return standin.Hits{Passages: []standin.Passage{raised, rejected}}
	})
	o.knowledge.Release(raised, rejected)
	o.models.Set(standin.Draft, both)
	_, id := o.ask("", question)
	o.changes(raised.Statement.ID, "authoritative")
	o.changes(rejected.Statement.ID, "rejected")
	o.loses(id)
	if left := o.kept(id); len(left.Claims) != 1 || left.Claims[0].Text != "Take the train." {
		t.Errorf("the answer is %+v", left)
	}
	o.proves(id, rejected.Statement.ID, "statement_ended")
}

// K09 says at once in an event that a statement is not valid any more.
func TestAClaimGoesWithItsStatement(t *testing.T) {
	t.Parallel()
	o := opens(t)
	statement := standin.Kept("reviewed", "Book early.")
	o.knowledge.Release(statement)
	o.models.Set(standin.Draft, both)
	_, id := o.ask("", question)
	o.invalidates("vector", wire.NewID())
	o.invalidates("statement", statement.Statement.ID)
	o.loses(id)
	if left := o.kept(id); len(left.Claims) != 1 || left.Claims[0].Text != "Take the train." {
		t.Errorf("the answer is %+v", left)
	}
}
