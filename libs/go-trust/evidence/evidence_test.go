// Tests of writing evidence against a stand-in that checks every entry as K13 does.

package evidence_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// writer returns the evidence writer of a component.
func writer(t *testing.T, kernel *trusttest.Kernel, workload string) *evidence.Writer {
	t.Helper()
	calls := kernel.Client(workload, evidence.Provider(kernel.Chain.Address), nil)
	return evidence.NewWriter(workload, calls, servicetest.Catalogue(t, workload))
}

// decision returns an entry about a decision of K03.
func decision(key, result string) evidence.Entry {
	return evidence.Entry{Type: "f.access", Key: key, Fields: map[string]any{
		"decision": result, "action": "read", "step": 6, "policy_version": "1.2.0",
	}}
}

// codeOf returns the code of a problem and that of its origin.
func codeOf(t *testing.T, err error) (string, string) {
	t.Helper()
	found, isProblem := problem.As(err)
	if !isProblem {
		t.Fatalf("not a problem: %v", err)
	}
	if found.Origin == nil {
		return found.Code, ""
	}
	return found.Code, found.Origin.Code
}

func TestWrittenEntryNamesItsSourceAndRun(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	place, err := writer(t, kernel, "k03").Write(ctx, decision("", "allowed"))
	if err != nil {
		t.Fatal(err)
	}
	call, _ := callctx.From(ctx)
	entry := kernel.Chain.Only(t, "f.access")
	if entry.Source != "k03" || entry.Purpose != "operations" || entry.Run != call.Run {
		t.Errorf("entry of %s for %s in run %s", entry.Source, entry.Purpose, entry.Run)
	}
	if place.Sequence != 0 || place.Hash == "" {
		t.Errorf("place in the chain %+v", place)
	}
}

func TestPersonalPartsStayApart(t *testing.T) {
	kernel := trusttest.New(t)
	person := wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	_, err := writer(t, kernel, "k18-features").Write(servicetest.Run(t), evidence.Entry{
		Type: "k18.feature", Fields: map[string]any{"feature": "web-search", "change": "activated"},
		Persons: []evidence.Person{{person, map[string]any{"actor": "Any Name"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if parts := kernel.Chain.Only(t, "k18.feature").Persons; len(parts) != 1 || parts[0].Pseudonym != person {
		t.Errorf("personal parts %+v", parts)
	}
}

func TestEveryUnitOfK02NamesPeople(t *testing.T) {
	kernel, person := trusttest.New(t), wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	calls := kernel.Client("k02-directory", evidence.Provider(kernel.Chain.Address), nil)
	_, err := evidence.NewWriter("k02-directory", calls, servicetest.Catalogue(t, "k02")).Write(
		servicetest.Run(t), evidence.Entry{
			Type: "k02.sign-in", Principal: person,
			Fields: map[string]any{"method": "oidc", "result": "success"},
		})
	if err != nil {
		t.Fatal(err)
	}
	if entry := kernel.Chain.Only(t, "k02.sign-in"); entry.Principal != person || entry.Source != "k02-directory" {
		t.Errorf("entry of %s about %q", entry.Source, entry.Principal)
	}
	for _, workload := range []string{"k03", "k020", "k03-k02"} {
		if evidence.NamesPeople(workload) {
			t.Errorf("%s may name people without their token", workload)
		}
	}
}

func TestSameKeyIsTheSameEntry(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	chain := writer(t, kernel, "k03")
	first, err := chain.Write(ctx, decision("one", "allowed"))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := chain.Write(ctx, decision("one", "allowed")); err != nil || again != first {
		t.Errorf("the repeat gives %+v, %v", again, err)
	}
	_, err = chain.Write(ctx, decision("one", "denied"))
	if code, origin := codeOf(t, err); code != "k03.internal.unexpected" || origin != "k13.conflict.idempotency" {
		t.Errorf("other content under the same key: %s from %s", code, origin)
	}
	if len(kernel.Chain.Entries("")) != 1 {
		t.Error("a repeat became an entry")
	}
}

func TestBatchIsAllOrNone(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	chain := writer(t, kernel, "k03")
	places, err := chain.WriteAll(ctx, []evidence.Entry{decision("a", "allowed"), decision("b", "denied")})
	if err != nil || len(places) != 2 || places[0] == places[1] {
		t.Fatalf("places %+v, %v", places, err)
	}
	if _, err := chain.WriteAll(ctx, []evidence.Entry{decision("c", "allowed"), decision("a", "denied")}); err == nil {
		t.Error("a batch with a conflict was accepted")
	}
	for _, size := range []int{0, 501} {
		if _, err := chain.WriteAll(ctx, make([]evidence.Entry, size)); err == nil {
			t.Errorf("a batch of %d entries was accepted", size)
		}
	}
	if found := len(kernel.Chain.Entries("f.access")); found != 2 {
		t.Errorf("%d entries", found)
	}
}

func TestDefectsAreFoundBeforeSending(t *testing.T) {
	kernel := trusttest.New(t)
	for name, entry := range map[string]evidence.Entry{
		"unknown type":    {Type: "f.unknown"},
		"another writer":  {Type: "k13.checkpoint"},
		"unknown field":   {Type: "f.access", Fields: map[string]any{"question": "x"}},
		"text in a field": {Type: "f.access", Fields: map[string]any{"rule": "a name with spaces"}},
		"personal part of a type without one": {
			Type: "f.access", Persons: []evidence.Person{{"p-01h2xcejqtf2nbrexx3vqjhp41", nil}},
		},
	} {
		_, err := writer(t, kernel, "k03").Write(servicetest.Run(t), entry)
		if code, origin := codeOf(t, err); code != "k03.internal.unexpected" || origin != "" {
			t.Errorf("%s: %s from %q", name, code, origin)
		}
	}
	if len(kernel.Chain.Entries("")) != 0 {
		t.Error("a defective entry was written")
	}
}

func TestWithoutConfirmationTheComponentHalts(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Chain.Fail("halted.provider")
	_, err := writer(t, kernel, "k03").Write(servicetest.Run(t), decision("", "allowed"))
	if code, origin := codeOf(t, err); code != "k03.halted.evidence" || origin != "k13.halted.provider" {
		t.Errorf("a halted chain gives %s from %s", code, origin)
	}
	kernel.Chain.Fail("forbidden.denied")
	_, err = writer(t, kernel, "k03").Write(servicetest.Run(t), decision("", "allowed"))
	if code, origin := codeOf(t, err); code != "k03.halted.evidence" || origin != "k13.forbidden.denied" {
		t.Errorf("a refused writer gives %s from %s", code, origin)
	}
	kernel.Chain.Fail("")
	if _, err = writer(t, kernel, "k03").Write(servicetest.Run(t), decision("", "allowed")); err != nil {
		t.Errorf("after the halt: %v", err)
	}
}

func TestRefusalOfAServerIsEvidence(t *testing.T) {
	kernel := trusttest.New(t)
	address := kernel.Serve("k14", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k14"),
		Provided: []server.Provided{{Contract: halt.Contract, Handlers: server.Handlers{
			"getState": func(context.Context, *server.Request) (*server.Answer, error) {
				return nil, errors.New("no state")
			},
		}}},
		Verifier: &callctx.Verifier{Audience: "k14"},
		Recorder: writer(t, kernel, "k14"),
	})
	ask := func(caller string) *problem.Problem {
		_, err := kernel.Client(caller, halt.Provider(address), nil).Call(
			servicetest.Run(t), "getState", client.Input{}, nil)
		received, _ := client.Received(err)
		return received
	}
	if refused := ask("k13"); refused == nil || refused.Code != "k14.forbidden.edge" || refused.Evidence == nil {
		t.Errorf("a caller that is no consumer gets %+v", refused)
	}
	if entry := kernel.Chain.Only(t, "system.refused"); entry.Source != "k14" ||
		string(entry.Fields) != `{"operation":"getState","caller":"k13","code":"k14.forbidden.edge"}` {
		t.Errorf("entry %s of %s", entry.Fields, entry.Source)
	}
	kernel.Chain.Fail("halted.provider")
	if halted := ask("k13"); halted == nil || halted.Code != "k14.halted.evidence" ||
		halted.Status != http.StatusServiceUnavailable {
		t.Errorf("without evidence the caller gets %+v", halted)
	}
}

func TestAComponentFindsWhatItHasWritten(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	start := time.Now()
	retrieval := func(object string) evidence.Entry {
		return evidence.Entry{Type: "f.retrieval.evidence", Fields: map[string]any{
			"evidence": object, "decision": "allowed", "route": "index",
		}}
	}
	var written []wire.EvidenceRef
	for _, object := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		place, err := writer(t, kernel, "k09").Write(ctx, retrieval(object))
		if err != nil {
			t.Fatal(err)
		}
		written = append(written, place)
	}
	if _, err := writer(t, kernel, "k03").Write(ctx, decision("", "allowed")); err != nil {
		t.Fatal(err)
	}
	// It asks during the call of a person, which does not change whose entries these are.
	call, _ := callctx.From(ctx)
	call.Token = &callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41", Area: "works"}
	ctx, end := callctx.With(ctx, call)
	defer end()
	find := func(workload, kind string, since time.Time) []wire.EvidenceRef {
		t.Helper()
		found := []wire.EvidenceRef{}
		reader := evidence.NewReader(kernel.Client(workload, evidence.Provider(kernel.Chain.Address), nil))
		err := reader.Each(ctx, kind, since, func(entry evidence.Stored) error {
			if call, _ := callctx.From(ctx); entry.Run != call.Run {
				t.Errorf("entry %d belongs to the run %q", entry.Sequence, entry.Run)
			}
			found = append(found, entry.Reference())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if found := find("k09-ingest", "f.retrieval.evidence", start); !slices.Equal(found, written) {
		t.Errorf("found %v, written %v", found, written)
	}
	if found := find("k09", "f.retrieval.evidence", time.Now().Add(time.Minute)); len(found) != 0 {
		t.Errorf("found %v from the future", found)
	}
	if found := find("k03", "f.retrieval.evidence", start); len(found) != 0 {
		t.Errorf("k03 finds entries of k09: %v", found)
	}
}

// behind returns the context of a call that a component makes while it works for a person.
func behind(t *testing.T, person callctx.Token) context.Context {
	t.Helper()
	call := callctx.NewCall("operations")
	call.Token = &person
	ctx, cancel := callctx.With(t.Context(), call)
	t.Cleanup(cancel)
	return ctx
}

func TestAComponentFindsItsEntriesOfARun(t *testing.T) {
	kernel := trusttest.New(t)
	person := callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41", Area: "sales"}
	source := kernel.Issuer.Session(person)
	chain := evidence.NewWriter("k03",
		kernel.Client("k03", evidence.Provider(kernel.Chain.Address), source), servicetest.Catalogue(t, "k03"))
	ctx, other := behind(t, person), behind(t, person)
	var written []wire.EvidenceRef
	for range 5 {
		place, err := chain.Write(ctx, decision("", "allowed"))
		if err != nil {
			t.Fatal(err)
		}
		written = append(written, place)
		if _, err := chain.Write(other, decision("", "denied")); err != nil {
			t.Fatal(err)
		}
	}
	call, _ := callctx.From(ctx)
	reader := evidence.NewReader(kernel.Client("k03", evidence.Provider(kernel.Chain.Address), nil))
	for from, expected := range map[uint64][]wire.EvidenceRef{0: written, written[1].Sequence + 1: written[2:]} {
		found := []wire.EvidenceRef{}
		err := reader.OfRun(other, call.Run, "f.access", from, func(entry evidence.Stored) error {
			if entry.Principal != person.Subject || entry.Area != person.Area || entry.Actor != "" {
				t.Errorf("entry of %q with %q in %q", entry.Principal, entry.Actor, entry.Area)
			}
			found = append(found, entry.Reference())
			return nil
		})
		if err != nil || !slices.Equal(found, expected) {
			t.Errorf("from %d: found %v, expected %v, %v", from, found, expected, err)
		}
	}
	enough := errors.New("enough")
	err := reader.OfRun(ctx, call.Run, "f.access", 0, func(evidence.Stored) error { return enough })
	if !errors.Is(err, enough) {
		t.Errorf("the search goes on after %v", err)
	}
}
