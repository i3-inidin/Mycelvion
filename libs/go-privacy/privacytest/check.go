// The cases that every component that keeps data of people passes.

package privacytest

import (
	"encoding/json/v2"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxPages bounds an export in a test.
const maxPages = 100

// Component is a running unit that keeps data of people.
type Component struct {
	// Workload is the name in its certificate, e.g. k16.
	Workload string
	// Address is where it serves its contracts, and Contract the one with the export.
	Address  string
	Contract *contract.Contract
	// Report is what the unit says about its health.
	Report func() unit.Report
	// Give lets the component have something about a person; Has reports whether it still has something
	// that an erasure has to take.
	Give func(t *testing.T, person wire.Pseudonym)
	Has  func(t *testing.T, person wire.Pseudonym) bool
	// LeavesOpen says that the component cannot look for everything about a person, so every erasure leaves
	// something to the controller: it ends as partial, with a note, and never as done or nothing_held.
	LeavesOpen bool
}

// cases runs the cases for one component.
type cases struct {
	Component

	k17          *K17
	installation *servicetest.Installation
	collector    *servicetest.Collector
	seen         []wire.Pseudonym
}

// Check runs all cases against a component whose unit has the settings of the stand-in, of the event
// transport and of the collector.
func Check(
	t *testing.T, installation *servicetest.Installation, collector *servicetest.Collector, k17 *K17,
	checked Component,
) {
	t.Helper()
	run := &cases{Component: checked, k17: k17, installation: installation, collector: collector}
	t.Run("access", run.access)
	t.Run("erasure", run.erasure)
	t.Run("legal hold", run.legalHold)
	t.Run("K17 does not answer", run.withoutAnswer)
	t.Run("asked again", run.again)
	t.Run("erased in K02 later", run.afterwards)
	t.Run("rectification and objection", run.others)
	t.Run("refused, then the old event again", run.refused)
	t.Run("nobody is named", run.silence)
}

// somebody returns a new person, about whom the component has something if known.
func (c *cases) somebody(t *testing.T, known bool) wire.Pseudonym {
	t.Helper()
	person := Somebody()
	c.seen = append(c.seen, person)
	if known {
		c.Give(t, person)
		if !c.Has(t, person) {
			t.Fatal("the test does not give the component anything about a person")
		}
	}
	return person
}

// expect waits for the only confirmation of a request and compares its result.
func (c *cases) expect(t *testing.T, request wire.ID, result string) Confirmation {
	t.Helper()
	said := c.k17.Confirmed(t, request, 1)
	if said.Result != result {
		t.Errorf("confirmed %q instead of %q", said.Result, result)
	}
	return said
}

// erased waits until an erasure has been confirmed so many times, and checks that the last confirmation says
// neither more nor less than what the component has done.
func (c *cases) erased(t *testing.T, request wire.ID, times int, known bool) {
	t.Helper()
	wanted := "nothing_held"
	switch {
	case c.LeavesOpen:
		wanted = "partial"
	case known:
		wanted = "done"
	}
	said := c.k17.Confirmed(t, request, times)
	if said.Result != wanted {
		t.Errorf("confirmed %q instead of %q", said.Result, wanted)
	}
	if c.LeavesOpen && said.Note == "" {
		t.Error("nobody learns what the component has left open")
	}
}

// access: the data of the person can be fetched, by K17 only, and nothing is confirmed that is not there.
func (c *cases) access(t *testing.T) {
	c.expect(t, c.k17.Open(t, privacy.Access, c.somebody(t, false)), "nothing_held")
	holder, _ := holders.Find(c.Workload)
	if holder.Export == nil {
		t.Fatalf("the registry of the holders names no export of %s, so nobody gets their data", c.Workload)
	}
	request := c.k17.Open(t, privacy.Access, c.somebody(t, true))
	said := c.expect(t, request, "done")
	operation, _ := c.Contract.Operation(holder.Export.Operation)
	address, err := operation.URL(map[string]string{"request": string(request)}, nil)
	if err != nil || said.Export != address {
		t.Errorf("the confirmation names %q instead of %q, %v", said.Export, address, err)
	}
	if code := c.fetch(t, operation, request, privacy.Purpose); code != "" {
		t.Errorf("K17 does not get the data: %s", code)
	}
	if code := c.fetch(t, operation, request, "audit"); !strings.HasPrefix(code, "forbidden.") {
		t.Errorf("an export for another purpose: %q", code)
	}
	if code := c.fetch(t, operation, wire.NewID(), privacy.Purpose); code != "invalid.not_found" {
		t.Errorf("an export for a request that K17 has not sent: %q", code)
	}
}

// fetch gets all pages of an export as K17 does and returns the reason of a refusal without the number
// of the component.
func (c *cases) fetch(t *testing.T, operation *contract.Operation, request wire.ID, purpose string) string {
	t.Helper()
	calls := c.installation.Client(workload, client.Provider{
		Workload: c.Workload, Address: c.Address, Contract: c.Contract,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(purpose))
	defer cancel()
	input := client.Input{Path: map[string]string{"request": string(request)}, Query: url.Values{}}
	for range maxPages {
		answer, err := calls.Call(ctx, operation.ID, input, nil)
		if received, refused := client.Received(err); refused {
			_, reason, _ := strings.Cut(received.Code, ".")
			return reason
		}
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Next string `json:"next"`
		}
		if err := json.Unmarshal(answer.Body, &page); err != nil {
			t.Fatalf("a page is no JSON object: %v", err)
		}
		if page.Next == "" {
			return ""
		}
		input.Query.Set("after", page.Next)
	}
	t.Errorf("the export has more than %d pages or no end", maxPages)
	return ""
}

// erasure: everything about the person goes, nothing about anybody else, and never without the question
// for legal holds.
func (c *cases) erasure(t *testing.T) {
	c.erased(t, c.k17.Open(t, privacy.Erasure, c.somebody(t, false)), 1, false)
	person, other := c.somebody(t, true), c.somebody(t, true)
	c.erased(t, c.k17.Open(t, privacy.Erasure, person), 1, true)
	if c.Has(t, person) {
		t.Error("the erasure is confirmed, but there is something left")
	}
	if !c.Has(t, other) {
		t.Error("the data of somebody else is gone")
	}
	if c.k17.Asked(person) == 0 {
		t.Error("the component erases without asking for legal holds")
	}
}

// legalHold: held data stays, K17 learns why, and the erasure ends when the hold does.
func (c *cases) legalHold(t *testing.T) {
	person := c.somebody(t, true)
	c.k17.Hold(person)
	request := c.k17.Open(t, privacy.Erasure, person)
	c.expect(t, request, refused)
	if !c.Has(t, person) {
		t.Fatal("the component erases what a legal hold keeps")
	}
	c.k17.Release(t, person)
	c.erased(t, request, 2, true)
	if c.Has(t, person) {
		t.Error("there is something left after the hold")
	}
}

// withoutAnswer: when nobody can say whether there is a legal hold nothing is erased, the unit says that
// something waits, and it goes on by itself.
func (c *cases) withoutAnswer(t *testing.T) {
	person := c.somebody(t, true)
	c.k17.Fail(true)
	request := c.k17.Open(t, privacy.Erasure, person)
	AwaitNotice(t, c.Report, true)
	if !c.Has(t, person) {
		t.Error("the component erases without an answer of K17")
	}
	c.k17.Fail(false)
	c.erased(t, request, 1, true)
	AwaitNotice(t, c.Report, false)
}

// AwaitNotice waits until a unit says that requests of people cannot be carried out, or no longer says
// so.
func AwaitNotice(t *testing.T, report func() unit.Report, wanted bool) {
	t.Helper()
	for end := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		notices := strings.Join(report().Notices, "\n")
		if strings.Contains(notices, "data requests: ") == wanted {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("a notice about data requests: expected %t, there is %q", wanted, notices)
		}
	}
}

// again: K17 gets the same confirmation when it asks a second time.
func (c *cases) again(t *testing.T) {
	request := c.k17.Open(t, privacy.Erasure, c.somebody(t, true))
	c.erased(t, request, 1, true)
	first := c.k17.Confirmed(t, request, 1)
	c.k17.Repeat(t, request)
	if second := c.k17.Confirmed(t, request, 2); second.Result != first.Result {
		t.Errorf("confirmed %q first and %q then", first.Result, second.Result)
	}
	c.k17.Complete(t, request)
}

// afterwards: what has come about the person since the confirmation goes too when K17 asks once more.
func (c *cases) afterwards(t *testing.T) {
	person := c.somebody(t, true)
	request := c.k17.Open(t, privacy.Erasure, person)
	c.erased(t, request, 1, true)
	c.Give(t, person)
	c.k17.Resume(t, request)
	c.erased(t, request, 2, true)
	if c.Has(t, person) {
		t.Error("asked once more, the component leaves something")
	}
}

// others: requests that a component often cannot carry out itself get an answer all the same.
func (c *cases) others(t *testing.T) {
	for _, kind := range []privacy.Kind{privacy.Rectification, privacy.Objection} {
		c.k17.Confirmed(t, c.k17.Open(t, kind, c.somebody(t, true)), 1)
	}
}

// refused: the event transport can deliver an old event again after the controller has refused the request. The
// component does not know the request any more then, and still acts on none of its kinds.
func (c *cases) refused(t *testing.T) {
	for _, kind := range []privacy.Kind{
		privacy.Access, privacy.Erasure, privacy.Rectification, privacy.Objection,
	} {
		person := c.somebody(t, true)
		c.k17.Hold(person) // Otherwise the erasure is over before anybody can refuse it.
		request := c.k17.Open(t, kind, person)
		c.k17.Confirmed(t, request, 1)
		c.settle(t)
		c.k17.Reject(t, request)
		c.k17.Release(t, person)
		before := c.k17.Checked(request)
		c.k17.Repeat(t, request)
		c.settle(t)
		if c.k17.Checked(request) == before {
			t.Errorf("%s: the component does not ask whether the request still counts", kind)
		}
		if said := len(c.k17.get(t, request).said); said != 1 {
			t.Errorf("%s: the component has acted on a request that was refused, and confirmed it %d times", kind, said)
		}
		if !c.Has(t, person) {
			t.Errorf("%s: the component has erased for a request that was refused", kind)
		}
	}
}

// settle waits until the component is done with everything that K17 has sent it before. It takes the events in their
// order, and works on one request after the other, the oldest first.
func (c *cases) settle(t *testing.T) {
	t.Helper()
	c.expect(t, c.k17.Open(t, privacy.Access, c.somebody(t, false)), "nothing_held")
}

// silence: neither the measurements nor the log name the people.
func (c *cases) silence(t *testing.T) {
	number, _, _ := strings.Cut(c.Workload, "-")
	c.collector.Await(t, c.Workload, "mycelvion."+number+".data-requests.confirmed")
	reported := c.collector.Reported(c.Workload)
	for _, person := range c.seen {
		if strings.Contains(reported, string(person)) {
			t.Errorf("K15 learns of %s", person)
		}
	}
}
