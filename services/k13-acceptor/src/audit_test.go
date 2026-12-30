// Reading with the rights of a person: K03 decides, and the answer has the entries of one area.

package main

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// auditor is a person who may read the evidence of the area sales.
const auditor = "p-01h2xcejqtf2nbrexx3vqjhp42"

// as returns what a component calls with: the token of a person who works in an area, or its own
// certificate alone when there is no person.
func (a *acceptor) as(
	workload, purpose string, run wire.ID, claims *callctx.Token,
) (context.Context, *client.Client) {
	a.t.Helper()
	call := callctx.NewCall(purpose)
	call.Run, call.Token = run, claims
	ctx, cancel := callctx.With(a.t.Context(), call)
	a.t.Cleanup(cancel)
	if claims == nil {
		return ctx, a.client(workload, nil)
	}
	return ctx, a.client(workload, a.kernel.Issuer.Session(*claims))
}

// scene writes one run with entries of two components, of two areas and of none.
func (a *acceptor) scene() wire.ID {
	a.t.Helper()
	run, sales := wire.NewID(), &callctx.Token{Subject: person, Area: "sales"}
	passage := evidence.Entry{Type: "f.retrieval.evidence", Key: "b", Fields: map[string]any{"decision": "allowed"}}
	for _, each := range []struct {
		workload string
		claims   *callctx.Token
		entry    evidence.Entry
	}{
		{"k05", sales, question("a", "web")},
		{"k05", &callctx.Token{Subject: person, Area: "finance"}, question("c", "web")},
		{"k05", nil, question("d", "web")},
		{"k09", sales, passage},
	} {
		ctx, calls := a.as(each.workload, "answer-question", run, each.claims)
		writer := evidence.NewWriter(each.workload, calls, servicetest.Catalogue(a.t, each.workload))
		if _, err := writer.Write(ctx, each.entry); err != nil {
			a.t.Fatal(err)
		}
	}
	return run
}

func TestAnAuditorReadsTheEntriesOfAnArea(t *testing.T) {
	unit := start(t)
	run := unit.scene()
	unit.kernel.Rules.Allow(func(asked trusttest.Asked) bool {
		scope := asked.Resource
		return asked.Subject == auditor && asked.Caller == "k13" && asked.Action == "audit.read" &&
			scope.Type == "AuditScope" && scope.ID == "sales" && scope.Attributes["area"] == "sales"
	})
	search := func(subject wire.Pseudonym, purpose, area string) ([]string, string) {
		ctx, calls := unit.as("k01", purpose, wire.NewID(), &callctx.Token{Subject: subject, Area: "sales"})
		query := url.Values{"run": {string(run)}}
		if area != "" {
			query.Set("area", area)
		}
		var page struct {
			Entries []shown `json:"entries"`
		}
		_, err := calls.Call(ctx, "searchEntries", client.Input{Query: query}, &page)
		var found []string
		for _, each := range page.Entries {
			found = append(found, strconv.FormatUint(each.Sequence, 10)+" "+each.Source)
		}
		return found, codeOf(err)
	}
	of := []string{"0 spiffe://test/k05", "3 spiffe://test/k09"}
	for name, test := range map[string]struct {
		subject       wire.Pseudonym
		purpose, area string
		found         []string
		code          string
	}{
		"own area":             {auditor, "audit", "", of, ""},
		"own area by its name": {auditor, "audit", "sales", of, ""},
		"another area":         {auditor, "audit", "finance", nil, "k13.forbidden.denied"},
		"another person":       {person, "audit", "", nil, "k13.forbidden.denied"},
		"own agents":           {person, "personal-memory", "", nil, "k13.unavailable.not_built"},
	} {
		if found, code := search(test.subject, test.purpose, test.area); !slices.Equal(found, test.found) ||
			code != test.code {
			t.Errorf("%s: %q, %s", name, found, code)
		}
	}
	unit.kernel.Rules.Fail("halted.provider")
	if found, code := search(auditor, "audit", ""); found != nil || code != "k13.halted.provider" {
		t.Errorf("without K03: %q, %s", found, code)
	}
	unit.end()
	stored := unit.entries()
	chained(t, stored, 5) // decisions are entries of K03; K13 adds one only about what is not built
	if last := stored[4]; last.Type != "system.refused" || last.Principal != person {
		t.Errorf("the last entry: %+v", last)
	}
}

func TestAnAuditorSeesSingleEntriesOfAnArea(t *testing.T) {
	unit := start(t)
	unit.scene()
	unit.kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Subject == auditor })
	for sequence, expected := range []string{"", "k13.invalid.not_found", "k13.invalid.not_found", ""} {
		ctx, calls := unit.as("k01", "audit", wire.NewID(), &callctx.Token{Subject: auditor, Area: "sales"})
		var found shown
		_, err := calls.Call(ctx, "getEntry", client.Input{
			Path: map[string]string{"sequence": strconv.Itoa(sequence)},
		}, &found)
		if codeOf(err) != expected || expected == "" && found.Leaf == "" {
			t.Errorf("entry %d: %+v, %v", sequence, found, err)
		}
	}
	ctx, calls := unit.as("k01", "audit", wire.NewID(), &callctx.Token{Subject: person, Area: "sales"})
	_, err := calls.Call(ctx, "getEntry", client.Input{Path: map[string]string{"sequence": "0"}}, nil)
	if received, _ := client.Received(err); received == nil || received.Code != "k13.forbidden.denied" ||
		received.Evidence == nil {
		t.Errorf("another person: %v", err)
	}
}

// After a restore a component does not know the runs whose effects it has lost.
func TestAComponentFindsItsEntriesOfATypeSinceATime(t *testing.T) {
	unit, before := start(t), time.Now()
	written := slices.Concat(unit.three(servicetest.Run(t), "first"), unit.three(servicetest.Run(t), "second"))
	find := func(workload string, since time.Time) (found []wire.EvidenceRef) {
		reader := evidence.NewReader(unit.client(workload, nil))
		err := reader.Each(servicetest.Run(t), "f.question", since, func(stored evidence.Stored) error {
			found = append(found, stored.Reference())
			return nil
		})
		if err != nil {
			t.Error(err)
		}
		return found
	}
	if found := find("k05", before); !slices.Equal(found, written) {
		t.Errorf("found %v", found)
	}
	if found := find("k05", time.Now().Add(time.Hour)); found != nil {
		t.Errorf("found entries of the future: %v", found)
	}
	if found := find("k09", before); found != nil {
		t.Errorf("another component found %v", found)
	}
}
