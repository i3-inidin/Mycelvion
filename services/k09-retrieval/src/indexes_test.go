// Tests of the indexes as administrators see them, and of work that they order again (K09 LLD 3.1).

package main

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/administration"
)

// abandon gives up work on a new item.
func (s *shelf) abandon(reason string) {
	s.t.Helper()
	object, _ := s.put("Trips are free.", nil)
	ctx := s.t.Context()
	if err := s.records.Order(ctx, knowledge.Derive, object, 1); err != nil {
		s.t.Fatal(err)
	}
	job, err := s.records.Take(ctx, knowledge.Derive, time.Hour)
	if err != nil || job == nil {
		s.t.Fatalf("the work is %+v, %v", job, err)
	}
	if err := s.records.PutBack(ctx, *job, knowledge.Setback{Failure: reason, Final: true}); err != nil {
		s.t.Fatal(err)
	}
}

// again is a request to repeat work.
func again(which map[string]any) client.Input {
	return client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: which}
}

func TestAnAdministratorOrdersWorkAgain(t *testing.T) {
	stage := furnish(t)
	stage.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == administrator && asked.Action == "knowledge.manage" &&
			asked.Resource.ID == "area/"+string(area)
	})
	stage.abandon("unreadable")
	stage.abandon("k09.internal.unexpected")
	person := stage.as(administrator, area)
	see := func(waiting int, givenUp ...knowledge.GivenUp) {
		t.Helper()
		expected := administration.Indexes{Generation: 1, Work: []administration.Left{
			{Work: knowledge.Derive, Waiting: waiting, GivenUp: len(givenUp)}, {Work: knowledge.Embed},
			{Work: knowledge.Publish}, {Work: knowledge.Remove},
		}, GivenUp: append([]knowledge.GivenUp{}, givenUp...)}
		var found administration.Indexes
		if person.must(operations, "getIndexes", client.Input{}, &found); !reflect.DeepEqual(found, expected) {
			t.Errorf("the indexes are %+v, expected %+v", found, expected)
		}
	}
	broken := knowledge.GivenUp{Work: knowledge.Derive, Source: stage.source.ID, Reason: "unreadable", Count: 1}
	failed := broken
	failed.Reason = "k09.internal.unexpected"
	see(0, failed, broken)

	var answer struct {
		Repeated int `json:"repeated"`
	}
	request := again(map[string]any{"kind": "derive", "source": stage.source.ID, "reason": failed.Reason})
	for range 2 { // the second is a repeat of the first
		if person.must(operations, "repeatWork", request, &answer); answer.Repeated != 1 {
			t.Errorf("%d pieces of work are ordered again", answer.Repeated)
		}
	}
	see(1, broken)
	entry := stage.Chain.Only(t, "k09.index")
	fields := decode[map[string]any](t, entry.Fields)
	if entry.Principal != administrator || !reflect.DeepEqual(fields, map[string]any{
		"area": string(area), "change": "repeated", "work": "derive", "source": string(stage.source.ID),
		"reason": failed.Reason, "count": 1.0,
	}) {
		t.Errorf("entry %+v, %v", entry, fields)
	}
	person.must(operations, "repeatWork", again(map[string]any{}), &answer)
	see(2)
	// Without any work there is nothing to prove.
	person.must(operations, "repeatWork", again(map[string]any{}), &answer)
	if entries := stage.Chain.Entries("k09.index"); answer.Repeated != 0 || len(entries) != 2 {
		t.Errorf("%d pieces of work, %d entries", answer.Repeated, len(entries))
	}
}

func TestNoWorkIsOrderedAgainWithoutRightOrProof(t *testing.T) {
	stage := furnish(t)
	stage.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Subject == administrator })
	stage.abandon("unreadable")
	stranger, person := stage.as(employee, area), stage.as(administrator, area)
	for operation, input := range map[string]client.Input{"getIndexes": {}, "repeatWork": again(map[string]any{})} {
		if refused := stranger.call(operations, operation, input, nil); refused == nil ||
			refused.Code != "k09.forbidden.denied" {
			t.Errorf("%s answers an employee with %+v", operation, refused)
		}
	}
	stage.Chain.Fail("halted.provider")
	if refused := person.call(operations, "repeatWork", again(map[string]any{}), nil); refused == nil ||
		refused.Code != "k09.halted.evidence" {
		t.Errorf("without K13 the answer is %+v", refused)
	}
	stage.Chain.Fail("")
	var found administration.Indexes
	person.must(operations, "getIndexes", client.Input{}, &found)
	if len(found.GivenUp) != 1 {
		t.Errorf("without a proof something was ordered: %+v", found)
	}
	other := stage.as(administrator, "legal")
	if other.must(operations, "getIndexes", client.Input{}, &found); found.Generation != 0 || len(found.GivenUp) != 0 {
		t.Errorf("another area sees %+v", found)
	}
}
