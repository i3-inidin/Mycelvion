// Tests of what K05 hands over and erases when a person asks for it (K05 LLD 3.3).

package main

import (
	"encoding/json/v2"
	"maps"
	"net/url"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// office plays K17 on the stage, with a real event transport, on which K09 can speak as well.
type office struct {
	*privacytest.K17
	*stage

	carrier *eventstest.Transport
}

func opens(t *testing.T) *office {
	t.Helper()
	made := &office{stage: prepare(t)}
	made.carrier = eventstest.Start(t, made.Installation, privacytest.Publisher,
		transport.Unit{Workload: "k09-ingest", Publishes: knowledge.Events},
		transport.Unit{Workload: "k05", Publishes: api.Events, Follows: []transport.Follow{
			{Provider: privacy.Events, Subject: privacy.Subject},
			{Provider: knowledge.Events, Subject: knowledge.Derivatives},
			{Provider: knowledge.Events, Subject: knowledge.Statements},
		}})
	made.K17 = privacytest.Start(t, made.Installation, made.carrier, "k05")
	maps.Copy(made.settings, made.carrier.Settings())
	maps.Copy(made.settings, made.Settings())
	made.settings["TELEMETRY_INTERVAL"], made.settings["DELETION_PAUSE"] = "1s", "100ms"
	made.knowledge.Release(standin.Original("Take the train."))
	made.open()
	return made
}

// give lets a person begin a conversation with a question.
func (o *office) give(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	operation, input := asked("", question)
	if status, code := o.call(person, operation, input, nil); code != "" {
		t.Fatalf("a question gives %d %s", status, code)
	}
}

// has reports whether there is a conversation of a person.
func (o *office) has(t *testing.T, person wire.Pseudonym) bool {
	t.Helper()
	return o.count("SELECT count(*) FROM conversation WHERE person = $1", string(person)) > 0
}

func TestK05KeepsTheRulesOfHolders(t *testing.T) {
	t.Parallel()
	o := opens(t)
	privacytest.Check(t, o.Installation, o.Collector, o.K17, privacytest.Component{
		Workload: "k05", Address: o.unit.Address(), Contract: api.Assistant,
		Report: o.unit.Report, Give: o.give, Has: o.has,
	})
}

// exported is what K17 gets.
type exported struct {
	Conversation struct {
		ID    wire.ID `json:"id"`
		Turns []struct {
			Question string `json:"question"`
			Claims   []struct {
				Text string `json:"text"`
			} `json:"claims"`
		} `json:"turns"`
	} `json:"conversation"`
	Closed string  `json:"closed"`
	Next   wire.ID `json:"next"`
}

// export fetches everything there is for a request, as K17 does.
func (o *office) export(t *testing.T, request wire.ID) []exported {
	t.Helper()
	calls := o.Client("k17", client.Provider{
		Workload: "k05", Address: o.unit.Address(), Contract: api.Assistant,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	var pages []exported
	input := client.Input{Path: map[string]string{"request": string(request)}, Query: url.Values{}}
	for {
		var page exported
		if _, err := calls.Call(ctx, "exportConversations", input, &page); err != nil {
			t.Fatal(err)
		}
		pages = append(pages, page)
		if page.Next == "" {
			return pages
		}
		input.Query.Set("after", string(page.Next))
	}
}

// A person also gets the conversation that they have deleted, as long as a legal hold keeps it.
func TestAPersonGetsAllTheirConversations(t *testing.T) {
	t.Parallel()
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	o.give(t, person)
	o.give(t, privacytest.Somebody())
	var listed []conversation
	o.call(person, "listConversations", client.Input{}, &listed)
	o.Hold(person)
	o.call(person, "deleteConversation", about(listed[1].ID), nil)
	request := o.Open(t, privacy.Access, person)
	o.Confirmed(t, request, 1)
	pages := o.export(t, request)
	if len(pages) != 2 || pages[0].Conversation.ID != listed[1].ID || pages[1].Conversation.ID != listed[0].ID {
		t.Fatalf("handed over: %+v", pages)
	}
	if pages[0].Closed == "" || pages[1].Closed != "" {
		t.Errorf("the first one ended %q, the second one %q", pages[0].Closed, pages[1].Closed)
	}
	turns := pages[0].Conversation.Turns
	if len(turns) != 1 || turns[0].Question != question || len(turns[0].Claims) != 1 {
		t.Errorf("the turns are %+v", turns)
	}
	said := o.Confirmed(t, o.Open(t, privacy.Rectification, person), 1)
	if said.Result != "partial" || said.Note == "" {
		t.Errorf("K05 corrects nothing itself, and says %+v", said)
	}
}

// An erasure has an entry for each of its steps, and what it has taken does not come back with a restore.
func TestAnErasureIsProvenAndStaysDone(t *testing.T) {
	t.Parallel()
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	// Identifiers have the version 7 everywhere.
	o.execute(`INSERT INTO conversation (id, person, area, channel, language, data_classes, key, wrapped, title,
  questions, created, active)
SELECT overlay(gen_random_uuid()::text placing '7' from 15 for 1)::uuid,
  person, area, channel, language, data_classes, key, wrapped, title, questions, created, active
FROM conversation, generate_series(1, 200)`)
	o.execute("CREATE TABLE backup AS SELECT * FROM conversation")
	request := o.Open(t, privacy.Erasure, person)
	if said := o.Confirmed(t, request, 1); said.Result != "done" || len(said.Evidence) != 2 {
		t.Errorf("confirmed: %+v", said)
	}
	named := 0
	for _, entry := range o.Chain.Entries("k05.conversation") {
		var fields struct {
			Conversations []wire.ID `json:"conversations"`
			Change        string    `json:"change"`
			Reason        string    `json:"reason"`
			Request       wire.ID   `json:"request"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			t.Fatal(err)
		}
		if fields.Change != "destroyed" || fields.Reason != "erasure" || fields.Request != request {
			t.Errorf("proven: %s", entry.Fields)
		}
		if entry.Principal == person {
			t.Error("the entry names the person")
		}
		named += len(fields.Conversations)
	}
	if named != 201 {
		t.Errorf("the entries name %d conversations", named)
	}
	o.restart("INSERT INTO conversation SELECT * FROM backup",
		"UPDATE replay SET known = known - interval '1 hour'")
	if o.has(t, person) {
		t.Error("a restored database gives erased conversations back")
	}
}

// Nothing goes without its proof, and nothing happens during a halt. The request waits meanwhile.
func TestAnErasureWaits(t *testing.T) {
	t.Parallel()
	o := opens(t)
	for name, hindrance := range map[string]struct{ begin, end func() }{
		"for its proof": {
			func() { o.Chain.Fail("halted.provider") },
			func() { o.Chain.Fail("") },
		},
		"for the end of a halt": {
			func() {
				o.Halts.Set(halt.Halt{Scope: halt.Installation})
				o.wait("the halt", func() bool {
					_, code := o.call(anna, "listConversations", client.Input{}, nil)
					return code == "halted.halt"
				})
			},
			func() { o.Halts.Set() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			person := privacytest.Somebody()
			o.give(t, person)
			hindrance.begin()
			request := o.Open(t, privacy.Erasure, person)
			privacytest.AwaitNotice(t, o.unit.Report, true)
			if !o.has(t, person) {
				t.Error("something is erased all the same")
			}
			hindrance.end()
			if said := o.Confirmed(t, request, 1); said.Result != "done" || o.has(t, person) {
				t.Errorf("then confirmed: %+v", said)
			}
			privacytest.AwaitNotice(t, o.unit.Report, false)
		})
	}
}
