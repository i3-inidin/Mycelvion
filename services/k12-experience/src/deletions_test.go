// Tests of forgetting what K09 has deleted, with its events and with its deletion log (K12 LLD 3.5).

package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/knowledge"
)

// layer stands for K09.
type layer struct {
	catalogue *problem.Catalogue
	bus       *events.Bus

	mu sync.Mutex
	// gone is the deletion log: the first deletion has the number 1.
	gone []wire.ID
	// statements are those that became invalid with an original.
	statements map[wire.ID][]wire.ID
	failure    string
}

// serves puts the deletion log of K09 on the stage.
func (l *layer) serves(s *stage, settings map[string]string) {
	l.catalogue = servicetest.Catalogue(s.t, "k09")
	settings["K09_ADDRESS"] = s.Serve("k09", server.Settings{
		Catalogue: l.catalogue, Verifier: s.Issuer.Verifier("k09"),
		Provided: []server.Provided{{
			Contract: knowledge.Retrieval, Handlers: server.Handlers{"listDeletions": l.list},
		}},
	})
}

// speaks connects K09 and the unit with a real event transport.
func (l *layer) speaks(s *stage, settings map[string]string) {
	l.bus = s.joins(s.carry(settings), "k09-ingest", knowledge.Events)
}

// list answers from the deletion log, two deletions at a time.
func (l *layer) list(_ context.Context, request *server.Request) (*server.Answer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failure != "" {
		return nil, l.catalogue.New(l.failure)
	}
	after, err := strconv.Atoi(request.Query.Get("after"))
	if err != nil {
		return nil, err
	}
	listed := []map[string]any{}
	for number := after + 1; number <= min(after+2, len(l.gone)); number++ {
		object := l.gone[number-1]
		deletion := map[string]any{"object": object, "sequence": number, "reason": "erasure", "evidence": place}
		if statements := l.statements[object]; len(statements) > 0 {
			deletion["statements"] = statements
		}
		listed = append(listed, deletion)
	}
	return server.JSON(http.StatusOK, map[string]any{"deletions": listed, "watermark": len(l.gone)}), nil
}

// deletes replaces the deletion log, or lets K09 fail.
func (l *layer) deletes(failure string, gone ...wire.ID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone, l.failure = gone, failure
}

// says publishes an event of K09.
func (l *layer) says(t *testing.T, kind string, data map[string]any) {
	t.Helper()
	publish(t, l.bus, kind, data)
}

// uses records a run that has used passages of some originals, with a correction by the person.
func (s *stage) uses(key string, objects ...wire.ID) wire.ID {
	s.t.Helper()
	assistant, parts := s.client("k05", anna), []map[string]any{}
	for _, object := range objects {
		parts = append(parts, map[string]any{
			"origin": "content_read", "kind": "passage", "ref": wire.NewID(), "object": object, "source": "graph",
		})
	}
	run, _, code := s.records(assistant, key, map[string]any{"task": "answer", "parts": parts})
	if code == "" {
		_, code = s.rates(assistant, run, "about "+key, map[string]any{"class": "wrong", "correction": "It says 12"})
	}
	if code != "" {
		s.t.Fatal(code)
	}
	return run
}

// corrected returns the keys of the feedback whose words are still there.
func (s *stage) corrected() string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(request, ', ' ORDER BY request), '') FROM feedback
WHERE correction IS NOT NULL`)
}

// forgotten waits until nothing in the database names an object.
func (s *stage) forgotten(object wire.ID) {
	s.t.Helper()
	s.wait("the object is still there", func() bool { return !strings.Contains(s.everything(), string(object)) })
}

func TestWhatIsDeletedIsForgotten(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.speaks)
	gone, stays := wire.NewID(), wire.NewID()
	run := s.uses("one", gone, stays)
	s.uses("two", stays)
	k09.says(t, "k09.original.deleted", map[string]any{"object": gone, "deletion_sequence": 1, "reason": "erasure"})
	s.forgotten(gone)
	parts := s.text("SELECT parts::text FROM record WHERE run = $1", string(run))
	if !strings.HasPrefix(parts, `[{"kind": "passage", "origin": "content_read", "source": "graph"}, {`) ||
		!strings.Contains(parts, string(stays)) {
		t.Errorf("what is left of the parts: %s", parts)
	}
	if left := s.corrected(); left != "about two" {
		t.Errorf("the words of a person are left about: %s", left)
	}
	proof := `{"cause":"original_deleted","object":"` + string(gone) + `","records":1}`
	if fields := s.fields("l.deletion"); fields != proof {
		t.Errorf("proven: %s", fields)
	}
}

func TestOnlyStatementsAreForgottenAmongDerivatives(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.speaks)
	vector, statement := wire.NewID(), wire.NewID()
	s.uses("one", vector, statement)
	for _, each := range []struct {
		kind       string
		derivative wire.ID
	}{{"vector", vector}, {"statement", statement}} {
		k09.says(t, "k09.derivative.invalidated", map[string]any{
			"derivative": each.derivative, "kind": each.kind, "cause": wire.NewID(),
		})
	}
	s.forgotten(statement)
	if !strings.Contains(s.everything(), string(vector)) {
		t.Error("an identifier of an index made something go")
	}
	if fields := s.fields("l.deletion"); !strings.Contains(fields, "statement_invalidated") {
		t.Errorf("proven: %s", fields)
	}
}

// Nothing goes before it is proven, and the event waits as long as that takes.
func TestADeletionWaitsForItsProof(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.speaks)
	gone := wire.NewID()
	s.uses("one", gone)
	s.Chain.Fail("halted.provider")
	k09.says(t, "k09.original.deleted", map[string]any{"object": gone, "deletion_sequence": 1, "reason": "erasure"})
	s.unit.Log.Attribute(t, "event not handled", "id")
	if !strings.Contains(s.everything(), string(gone)) || len(s.Chain.Entries("l.deletion")) > 0 {
		t.Error("a deletion took place without its proof")
	}
	s.Chain.Fail("")
	s.forgotten(gone)
}

func TestADeletionIsProvenOnceAndRepeated(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.speaks)
	gone := wire.NewID()
	s.uses("one", gone)
	mend := s.breaks("record")
	k09.says(t, "k09.original.deleted", map[string]any{"object": gone, "deletion_sequence": 1, "reason": "erasure"})
	s.unit.Log.Attribute(t, "event not handled", "id")
	if proofs := s.Chain.Entries("l.deletion"); len(proofs) != 1 || !strings.Contains(s.everything(), string(gone)) {
		t.Errorf("after the failure the object is gone, or proven is %v", proofs)
	}
	mend()
	s.forgotten(gone)
	if proofs := s.Chain.Entries("l.deletion"); len(proofs) != 1 {
		t.Errorf("proven: %v", proofs)
	}
}

// The nightly comparison makes up for lost events, and for records that came after the deletion.
func TestEveryNightTheDeletionsAreCompared(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.serves)
	gone := []wire.ID{wire.NewID(), wire.NewID(), wire.NewID()}
	stays := wire.NewID()
	s.uses("one", gone[0], stays)
	s.uses("two", gone[2])
	k09.deletes("", gone...)
	s.set(s.now().AddDate(0, 0, 1))
	s.forgotten(gone[0])
	s.forgotten(gone[2])
	s.wait("the first comparison ends", func() bool { return s.text("SELECT latest::text FROM comparison") == "3" })

	s.uses("late", gone[1], stays)
	s.set(s.now().AddDate(0, 0, 1))
	s.forgotten(gone[1])
	if !strings.Contains(s.everything(), string(stays)) || len(s.Chain.Entries("l.deletion")) != 3 {
		t.Errorf("%d deletions are proven", len(s.Chain.Entries("l.deletion")))
	}

	s.wait("the second comparison ends", func() bool { return s.text("SELECT previous::text FROM comparison") == "3" })
	restored := wire.NewID()
	s.uses("before the restore", restored)
	k09.deletes("", restored)
	s.set(s.now().AddDate(0, 0, 1))
	s.forgotten(restored)
}

// A record names a statement by its own ID, so the original that is deleted does not lead to it. The unit gets
// no events here, only the deletion log.
func TestALostEventAboutAStatementIsMadeGood(t *testing.T) {
	original, statement, stays := wire.NewID(), wire.NewID(), wire.NewID()
	k09 := &layer{statements: map[wire.ID][]wire.ID{original: {wire.NewID(), statement}}}
	s := start(t, k09.serves)
	s.uses("one", statement, stays)
	k09.deletes("", wire.NewID(), original)
	s.set(s.now().AddDate(0, 0, 1))
	s.forgotten(statement)
	if !strings.Contains(s.everything(), string(stays)) {
		t.Error("what is still valid is gone, too")
	}
	proof := `{"cause":"statement_invalidated","object":"` + string(statement) + `","records":1}`
	if fields := s.fields("l.deletion"); fields != proof {
		t.Errorf("proven: %s", fields)
	}
}

// The end of a statement takes nothing from K12: its text is not deleted, and the words of the person can be the
// reason why it has ended. When its source is deleted later, both have to go.
func TestTheWordsAboutAnEndedStatementGoWithItsSource(t *testing.T) {
	original, statement := wire.NewID(), wire.NewID()
	k09 := &layer{statements: map[wire.ID][]wire.ID{original: {statement}}}
	s := start(t, k09.speaks, k09.serves)
	s.uses("one", statement)
	k09.says(t, "k09.statement.changed", map[string]any{"statement": statement, "status": "rejected"})
	other := wire.NewID()
	k09.deletes("", other)
	s.set(s.now().AddDate(0, 0, 1))
	s.wait("the first comparison ends", func() bool { return s.text("SELECT latest::text FROM comparison") == "1" })
	if left := s.corrected(); left != "about one" || !strings.Contains(s.everything(), string(statement)) {
		t.Errorf("after the end of the statement the words are left about: %q", left)
	}
	if proven := s.Chain.Entries("l.deletion"); len(proven) > 0 {
		t.Errorf("proven are %+v", proven)
	}

	k09.deletes("", other, original)
	s.set(s.now().AddDate(0, 0, 1))
	s.forgotten(statement)
	if left := s.corrected(); left != "" {
		t.Errorf("after the deletion of its source the words are left about: %q", left)
	}
	proof := `{"cause":"statement_invalidated","object":"` + string(statement) + `","records":1}`
	if fields := s.fields("l.deletion"); fields != proof {
		t.Errorf("proven: %s", fields)
	}
}

func TestSomebodyHearsThatNothingIsCompared(t *testing.T) {
	k09 := &layer{}
	s := start(t, k09.serves)
	noticed := func() bool { return s.noticed("deletions") }
	if noticed() {
		t.Error("a notice on the first day")
	}
	k09.deletes("halted.provider")
	s.set(s.now().AddDate(0, 0, 3))
	s.wait("nobody hears that K09 does not answer", noticed)
	k09.deletes("")
	s.wait("the notice stays", func() bool { return !noticed() })
}
