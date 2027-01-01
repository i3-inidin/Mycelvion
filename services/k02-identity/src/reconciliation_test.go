// Tests of the unit k02-reconciler: it reads the directory of an IDM over the network, and what it finds
// there takes the platform from people within a bound (K02 LLD 6.3 and 6.4). They mostly wait, so they run
// side by side.

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// complete is the entry of a comparison without anything to report.
const complete = `"finding":"none","idm":"staff","result":"complete"}`

// listed lets K02 read the directory of an IDM.
func listed(there *idmtest.IDM) map[string]any {
	return map[string]any{"listing": map[string]any{"address": there.Directory()}}
}

// employed returns the account of the person who has signed in at the door.
func employed(groups ...string) idmtest.Account {
	return idmtest.Account{Person: idmtest.Person{Subject: "7f1c", User: "ada", Display: "Ada Example", Groups: groups}}
}

// lister is an installation in which K02 reads the directory of an IDM.
type lister struct {
	*door

	store *store.Store
}

// openLister returns one in which Ada works at the IDM. Nothing is compared yet.
func openLister(t *testing.T) *lister {
	t.Helper()
	made := &lister{door: openDoorWith(t, listed)}
	made.idm.Employ([]idmtest.Account{employed("g-staff", "g-works")}, "g-trade")
	made.store = made.inside()
	return made
}

// makeDue is a comparison at the end of its interval.
const makeDue = "UPDATE comparison SET due = clock_timestamp()"

// execute changes something in the database of K02.
func execute(t *testing.T, inside *store.Store, statement string, arguments ...any) {
	t.Helper()
	err := inside.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// compared waits for a number of comparisons in the evidence chain and returns the last one.
func (s *stage) compared(number int) string {
	s.t.Helper()
	var last string
	s.wait("the entry of a comparison", func() bool {
		entries := s.Chain.Entries("k02.reconcile")
		if len(entries) != number {
			return false
		}
		last = string(entries[number-1].Fields)
		return true
	})
	return last
}

// noticeOf returns what a unit says about its comparisons, or nothing.
func noticeOf(running *trusttest.Unit) string {
	for _, notice := range running.Report().Notices {
		if strings.HasPrefix(notice, "comparison with staff") {
			return notice
		}
	}
	return ""
}

func TestWhoLeavesTheIDMLosesThePlatform(t *testing.T) {
	t.Parallel()
	lister, ctx := openLister(t), servicetest.Run(t)
	_, first := lister.session(ctx)
	grace := employed("g-staff", "g-works")
	grace.Subject, grace.User, grace.Display = "4b2a", "grace", "Grace Example"
	lister.idm.Employ([]idmtest.Account{employed("g-staff", "g-works"), grace}, "g-trade")
	lister.another(reconcilerUnit)
	// The listing keeps Ada from now on, and Grace needs no sign-in to be known.
	if last := lister.compared(1); last != `{"corrections":2,`+complete {
		t.Errorf("recorded %s", last)
	}
	if _, failure := lister.goOn(ctx, first.Identity); failure != "" {
		t.Errorf("the session of somebody who is still there: %q", failure)
	}
	lister.idm.Employ([]idmtest.Account{grace}, "g-trade")
	execute(t, lister.store, makeDue)
	if last := lister.compared(2); last != `{"corrections":1,`+complete {
		t.Errorf("recorded %s", last)
	}
	if _, failure := lister.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of somebody who has left: %q", failure)
	}
	ada := lister.found()
	if ada.State != directory.Deprovisioned {
		t.Errorf("ada is %s", ada.State)
	}
	lister.expect("k02.person.provisioned", "k02.person.changed", "k02.person.provisioned",
		"k02.person.deprovisioned", "k02.revocation")
	// Everything that a comparison does is one run.
	people, comparisons := lister.Chain.Entries("k02.person"), lister.Chain.Entries("k02.reconcile")
	last := people[len(people)-1]
	if string(last.Fields) != `{"change":"deprovisioned","source":"reconcile"}` || last.Principal != ada.Pseudonym ||
		last.Run != comparisons[1].Run || last.Purpose != directory.Purpose || comparisons[1].Principal != "" {
		t.Errorf("recorded %+v with %+v", last, comparisons[1])
	}
}

func TestAnIDMThatDoesNotAnswerTakesNothingFromAnybody(t *testing.T) {
	t.Parallel()
	lister, ctx := openLister(t), servicetest.Run(t)
	_, first := lister.session(ctx)
	lister.idm.Say(idmtest.Fault{Directory: func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusBadGateway)
		return true
	}})
	reader := lister.another(reconcilerUnit)
	const unreachable = `{"corrections":0,"finding":"none","idm":"staff","result":"unreachable"}`
	if last := lister.compared(1); last != unreachable {
		t.Errorf("recorded %s", last)
	}
	reader.Address() // The unit is ready although an IDM does not answer: there may be others.
	lister.wait("a notice", func() bool { return strings.Contains(noticeOf(reader), "status 502") })
	if _, failure := lister.goOn(ctx, first.Identity); failure != "" {
		t.Errorf("without the IDM: %q", failure)
	}
	lister.idm.Say(idmtest.Fault{})
	execute(t, lister.store, makeDue)
	if last := lister.compared(2); last != `{"corrections":1,`+complete {
		t.Errorf("recorded %s", last)
	}
	lister.wait("no notice any more", func() bool { return noticeOf(reader) == "" })
}

func TestWhoLosesTheirGroupsLosesThemWhileTheKeyOfTheNamesIsHalted(t *testing.T) {
	t.Parallel()
	lister, ctx := openLister(t), servicetest.Run(t)
	_, first := lister.session(ctx)
	grace := employed("g-staff")
	grace.Subject, grace.User, grace.Display = "4b2a", "grace", "Grace Example"
	lister.idm.Employ([]idmtest.Account{employed("g-trade"), grace}, "g-works")
	lister.Vault.HaltWrapping("k02.data")
	before := lister.Vault.Used("unwrap k02.data")
	reader := lister.another(reconcilerUnit)
	if last := lister.compared(1); last != `{"corrections":1,"finding":"none","idm":"staff","result":"partial"}` {
		t.Errorf("recorded %s", last)
	}
	lister.wait("a notice", func() bool { return strings.Contains(noticeOf(reader), "k02.data is halted") })
	if _, failure := lister.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of somebody without an allowed group: %q", failure)
	}
	if asked := lister.Vault.Used("unwrap k02.data") - before; asked != 1 {
		t.Errorf("K18 was asked %d times for the key of the index", asked)
	}
	lister.Vault.Release()
	time.Sleep(time.Second) // so long the unit does not ask again
	execute(t, lister.store, makeDue)
	if last := lister.compared(2); last != `{"corrections":1,`+complete {
		t.Errorf("recorded %s", last)
	}
	if person, err := lister.people.Find(ctx, directory.Subject{Issuer: lister.idm.Address, ID: "4b2a"}); err != nil ||
		person == nil || person.State != directory.Active {
		t.Errorf("after the halt grace is %+v, %v", person, err)
	}
	lister.wait("no notice any more", func() bool { return noticeOf(reader) == "" })
}

func TestAMissingGroupIsReportedBeforeItCounts(t *testing.T) {
	t.Parallel()
	lister, ctx := openLister(t), servicetest.Run(t)
	_, first := lister.session(ctx)
	lister.idm.Employ([]idmtest.Account{employed("g-staff")}, "g-trade")
	reader := lister.another(reconcilerUnit)
	const missing = `"finding":"mapped_group_missing","idm":"staff","result":"complete"}`
	if last := lister.compared(1); last != `{"corrections":1,`+missing {
		t.Errorf("recorded %s", last)
	}
	lister.wait("a notice", func() bool { return strings.Contains(noticeOf(reader), "g-works") })
	if _, failure := lister.goOn(ctx, first.Identity); failure != "" {
		t.Errorf("within a day: %q", failure)
	}
	execute(t, lister.store, "UPDATE missing_group SET since = since - interval '25 hours'")
	execute(t, lister.store, makeDue)
	if last := lister.compared(2); last != `{"corrections":1,`+missing {
		t.Errorf("recorded %s", last)
	}
	if _, failure := lister.goOn(ctx, first.Identity); failure != "invalid_grant" || len(lister.found().Areas) != 0 {
		t.Errorf("after a day: %q, %+v", failure, lister.found())
	}
	// Somebody is told about the group once, although every comparison finds it missing.
	lister.expect("k02.person.provisioned", "k02.person.changed", "k02.finding", "k02.person.changed")
	told := lister.heard.data(t, "k02.finding")
	if told["finding"] != "mapped_group_missing" || told["reference"] != "staff" || told["evidence"] == nil {
		t.Errorf("told %v", told)
	}
}

func TestInstancesShareTheWork(t *testing.T) {
	t.Parallel()
	lister := openLister(t)
	asked := make(chan struct{}, 1)
	lister.idm.Say(idmtest.Fault{Directory: func(_ http.ResponseWriter, r *http.Request) bool {
		asked <- struct{}{}
		<-r.Context().Done()
		return true
	}})
	first := lister.another(reconcilerUnit)
	select {
	case <-asked:
	case <-time.After(patience):
		t.Fatal("nobody asks the IDM")
	}
	second := lister.another(reconcilerUnit)
	second.Address()
	// The first instance ends in the middle. What it has begun is due again, and the other one makes it.
	lister.idm.Say(idmtest.Fault{})
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	if last := lister.compared(1); last != `{"corrections":1,`+complete {
		t.Errorf("recorded %s", last)
	}
	lister.wait("no notice any more", func() bool { return noticeOf(second) == "" })
	if len(asked) != 0 {
		t.Error("both instances have asked the IDM at the same time")
	}
	third := lister.another(reconcilerUnit)
	third.Address()
	lister.wait("what the other instance has found", func() bool { return noticeOf(third) == "" })
	if entries := lister.Chain.Entries("k02.reconcile"); len(entries) != 1 {
		t.Errorf("%d comparisons", len(entries))
	}
}

// TestRightsEndInTime measures how long another component still takes a token after the IDM has disabled the
// person: when the IDM pushes it, and when the push is lost and the next comparison finds it.
func TestRightsEndInTime(t *testing.T) {
	t.Parallel()
	pusher, ctx := openPusherWith(t, listed), servicetest.Run(t)
	ada, there := pusher.bring(adaText), employed("g-staff", "g-works")
	pusher.idm.Employ([]idmtest.Account{there}, "g-trade")
	pusher.another(reconcilerUnit)
	pusher.compared(1)
	k09, inside := pusher.stage.verifier("k09"), pusher.inside()
	for _, test := range []struct {
		name string
		end  func()
		// The list of what was cut off is read every ten seconds, and the reconciler asks every five
		// whether a comparison is due. The rest is for a busy machine.
		limit time.Duration
	}{
		{"with a push", func() { pusher.change(ada, `{"op": "replace", "path": "active", "value": false}`) },
			10*time.Second + 5*time.Second},
		{"when the push is lost", func() {
			there.Disabled = true
			pusher.idm.Employ([]idmtest.Account{there}, "g-trade")
			execute(t, inside, makeDue)
		}, 10*time.Second + 5*time.Second + 5*time.Second},
	} {
		pusher.change(ada, `{"op": "replace", "path": "active", "value": true}`)
		pusher.enterAfterwards()
		_, first := pusher.session(ctx)
		next, failure := pusher.goOn(ctx, first.Identity)
		if failure != "" || !pusher.passes(k09, next.Access) {
			t.Fatalf("%s: K09 does not take the token of somebody who is there, %q", test.name, failure)
		}
		began := time.Now()
		for test.end(); pusher.passes(k09, next.Access); time.Sleep(50 * time.Millisecond) {
			if took := time.Since(began); took > test.limit {
				t.Fatalf("%s: K09 still takes the token after %s", test.name, took)
			}
		}
		t.Logf("%s: K09 refuses the token after %s", test.name, time.Since(began))
	}
	var ahead time.Duration
	if err := inside.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT due - clock_timestamp() FROM comparison").Scan(&ahead)
	}); err != nil || ahead > standardInterval*time.Minute {
		t.Errorf("the next comparison is due in %s, %v", ahead, err)
	}
}

// passes reports whether a component takes a token of K01, or refuses it because of a cut-off.
func (d *door) passes(verifier *callctx.Verifier, token string) bool {
	d.t.Helper()
	request := httptest.NewRequest(http.MethodPost, "https://"+verifier.Audience+".test/v1/work", nil)
	if err := callctx.Authorize(d.t.Context(), request, token, d.own); err != nil {
		d.t.Fatal(err)
	}
	_, err := verifier.Verify(request)
	if err != nil && !errors.Is(err, callctx.ErrRevoked) {
		d.t.Fatalf("refused for another reason: %v", err)
	}
	return err == nil
}

// enterAfterwards signs the person in at the IDM again, later than everything that was cut off so far. A
// token carries the time of the sign-in in whole seconds.
func (d *door) enterAfterwards() {
	d.t.Helper()
	cut := d.found().RevokedBefore
	time.Sleep(time.Until(cut.Add(time.Second)))
	d.enter("g-staff", "g-works")
}
