// Tests of the comparison of the directory with a listing (K02 LLD 6.3).

package reconcile_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

func TestAComparisonTakesOverWhatTheIDMLists(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		bench.signIn("ada", "gone", "disabled")
		disabled := account("disabled", "g-staff")
		disabled.Active = new(false)
		bench.accounts = []reconcile.Entry{
			account("ada", "g-staff"), account("grace", "g-staff"), account("guest"), disabled, account(""),
		}
		// Everybody was changed just now; the listing has to be newer than that.
		time.Sleep(time.Second)
		results := bench.compare(interval + time.Minute)
		if len(results) != 2 || results[1] != (reconcile.Result{Outcome: reconcile.Complete, Recorded: true}) {
			t.Fatalf("results %+v", results)
		}
		// Ada is not kept by her sign-ins any more; grace is new.
		if first := results[0]; first.Outcome != reconcile.Complete || first.Corrections != 4 || first.Notice != "" {
			t.Errorf("the first comparison: %+v", first)
		}
		for subject, expected := range map[string]directory.State{
			"ada": directory.Active, "grace": directory.Active, "disabled": directory.Suspended,
			"gone": directory.Deprovisioned, "guest": "",
		} {
			if found := bench.state(subject); found != expected {
				t.Errorf("%s is %q", subject, found)
			}
		}
		if err := bench.runs.State(); err != nil {
			t.Errorf("state %v", err)
		}
	})
}

func TestAListingThatCannotBeTrueChangesNothing(t *testing.T) {
	nobody := errors.New("no answer")
	for name, test := range map[string]struct {
		accounts []reconcile.Entry
		silence  error
		outcome  reconcile.Outcome
		words    string
	}{
		"no answer":  {nil, nobody, reconcile.Unreachable, "no answer"},
		"nobody":     {nil, nil, reconcile.Partial, "names nobody"},
		"no subject": {[]reconcile.Entry{account(""), account("")}, nil, reconcile.Partial, "names nobody"},
		"other identifiers": {[]reconcile.Entry{
			{Subject: "0001", Active: new(true), Names: directory.Names{User: "Ada"}, Groups: []string{"g-staff"}},
		}, nil, reconcile.Partial, "subject_attribute"},
	} {
		synctest.Test(t, func(t *testing.T) {
			bench := newBench(t, directory.Rule{})
			bench.signIn("ada", "grace")
			bench.accounts, bench.silence = test.accounts, test.silence
			time.Sleep(time.Second)
			results := bench.compare(90 * time.Second)
			if len(results) != 2 || !results[0].Failed || !results[1].Failed {
				t.Fatalf("%s: results %+v", name, results)
			}
			// It is tried again soon, and one entry of the evidence chain is enough for all of them.
			first := results[0]
			if first.Outcome != test.outcome || first.Corrections != 0 || !first.Recorded || results[1].Recorded {
				t.Errorf("%s: results %+v", name, results)
			}
			if err := bench.runs.State(); err == nil || !strings.Contains(err.Error(), test.words) {
				t.Errorf("%s: an administrator reads %v", name, err)
			}
			if bench.state("ada") != directory.Active || bench.state("grace") != directory.Active {
				t.Errorf("%s: somebody lost the platform", name)
			}
			bench.believes(name)
		})
	}
}

// believes checks that a true listing counts again after one that could not be true: grace has left.
func (b *bench) believes(name string) {
	b.t.Helper()
	b.accounts, b.silence = []reconcile.Entry{account("ada", "g-staff")}, nil
	results := b.compare(time.Minute)
	if len(results) != 1 || results[0].Outcome != reconcile.Complete || b.runs.State() != nil {
		b.t.Errorf("%s: with a true listing %+v, %v", name, results, b.runs.State())
	}
	if found := b.state("grace"); found != directory.Deprovisioned {
		b.t.Errorf("%s: with a true listing grace is %q", name, found)
	}
}

func TestNobodyLosesThePlatformWithoutAClearAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		bench.signIn("ada", "admin", "between", "odd")
		silent, odd := account("admin"), account("odd", "g-staff")
		silent.Active, odd.Names.Display = nil, "\xff"
		stranger := silent
		stranger.Subject = "root"
		bench.accounts = []reconcile.Entry{account("ada", "g-staff"), silent, stranger, odd}
		bench.hidden = []string{"between"}
		time.Sleep(time.Second)
		check := func(expected ...string) {
			t.Helper()
			results := bench.compare(interval - time.Minute)
			if len(results) != 1 || results[0].Outcome != reconcile.Partial || results[0].Failed {
				t.Fatalf("results %+v", results)
			}
			for _, words := range expected {
				if !strings.Contains(results[0].Notice, words) {
					t.Errorf("%q does not say %q", results[0].Notice, words)
				}
			}
			for _, subject := range []string{"ada", "admin", "between", "odd"} {
				if bench.state(subject) != directory.Active {
					t.Errorf("%s is %s", subject, bench.state(subject))
				}
			}
		}
		check("they may still sign in there: 1", "not in its listing: 1", "cannot be used: 1")
		bench.hidden, bench.doubt = nil, errors.New("status 500")
		time.Sleep(time.Minute)
		check("it still has them: 1", "status 500")
	})
}

func TestAListingGoesOnWithoutTheKeyOfTheNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		bench.signIn("ada", "gone", "disabled")
		disabled := account("disabled", "g-staff")
		disabled.Active = new(false)
		bench.accounts = []reconcile.Entry{account("ada", "g-staff"), disabled, account("new", "g-staff")}
		time.Sleep(time.Second)
		bench.vault.Failure = directory.ErrNamesHalted
		results := bench.compare(interval - time.Minute)
		if len(results) != 1 || results[0].Outcome != reconcile.Partial || results[0].Failed ||
			results[0].Corrections != 3 || !strings.Contains(results[0].Notice, "the key k02.data is halted: 3") {
			t.Fatalf("results %+v", results)
		}
		for subject, expected := range map[string]directory.State{
			"ada": directory.Active, "disabled": directory.Suspended, "gone": directory.Deprovisioned, "new": "",
		} {
			if found := bench.state(subject); found != expected {
				t.Errorf("%s is %q", subject, found)
			}
		}
		if err := bench.runs.State(); err == nil || !strings.Contains(err.Error(), "k02.data") {
			t.Errorf("an administrator reads %v", err)
		}
		bench.vault.Failure = nil
		results = bench.compare(interval)
		last := results[len(results)-1]
		if last.Outcome != reconcile.Complete || bench.state("new") != directory.Active {
			t.Errorf("after the halt %+v, the new one is %q", last, bench.state("new"))
		}
	})
}

func TestTheMembersOfAMissingGroupKeepItForADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		bench.signIn("ada")
		bench.accounts, bench.groups = []reconcile.Entry{account("ada"), account("grace")}, nil
		time.Sleep(time.Second)
		results := bench.compare(reconcile.Grace - time.Minute)
		last := results[len(results)-1]
		if !last.MissingGroup || last.Outcome != reconcile.Complete || !strings.Contains(last.Notice, "g-staff") {
			t.Errorf("result %+v", last)
		}
		if err := bench.runs.State(); err == nil || !strings.Contains(err.Error(), "g-staff") {
			t.Errorf("an administrator reads %v", err)
		}
		if bench.state("ada") != directory.Active || bench.state("grace") != "" {
			t.Errorf("within the day ada is %q, grace %q", bench.state("ada"), bench.state("grace"))
		}
		bench.compare(interval + time.Minute)
		if bench.state("ada") != directory.Suspended {
			t.Errorf("after the day ada is %q", bench.state("ada"))
		}
		// An empty group that is there is no mistake.
		bench.groups = []string{"g-staff"}
		if results = bench.compare(interval + time.Minute); results[0].MissingGroup || bench.runs.State() != nil {
			t.Errorf("with the group again %+v, %v", results, bench.runs.State())
		}
	})
}

func TestAComparisonLeavesTimeForSignIns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		for number := range 250 {
			bench.accounts = append(bench.accounts, account(strconv.Itoa(number), "g-staff"))
		}
		results := bench.compare(time.Minute)
		if len(results) != 1 || results[0].Corrections != 250 || bench.settled != 2 {
			t.Errorf("results %+v, waited %d times", results, bench.settled)
		}
	})
}

func TestAComparisonThatTakesTooLongIsBrokenOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		bench.signIn("ada", "gone")
		bench.accounts = []reconcile.Entry{account("ada", "g-staff")}
		bench.during, bench.doubt = func() { time.Sleep(2 * interval) }, context.DeadlineExceeded
		results := bench.compare(2*interval + time.Second)
		if len(results) != 1 || !results[0].Failed || !strings.Contains(results[0].Notice, "takes longer") {
			t.Errorf("results %+v", results)
		}
	})
}

func TestAnAdministratorHearsThatNothingIsCompared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bench := newBench(t, directory.Rule{})
		if err := bench.runs.State(); err == nil {
			t.Error("before the first comparison everything is in order")
		}
		bench.outage = errors.New("no database")
		if results := bench.compare(time.Minute); len(results) != 0 {
			t.Errorf("results %+v", results)
		}
		if err := bench.runs.State(); err == nil || !strings.Contains(err.Error(), "no database") {
			t.Errorf("state %v", err)
		}
	})
}
