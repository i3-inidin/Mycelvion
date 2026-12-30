package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// soft makes a budget one that only reports.
func soft(budget *budgets.Budget) { budget.Hard = false }

// A thousand calls at the same time get exactly what the budget has, and none of their costs is lost.
func TestParallelReservationsDoNotOverspend(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Area, "sales", 600)
	var calls sync.WaitGroup
	var mu sync.Mutex
	var granted []wire.ID
	for range 1000 {
		calls.Go(func() {
			wish := s.wish(anna, 1)
			_, err := s.ask(wish, string(wish.ID))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				granted = append(granted, wish.ID)
			} else if !errors.Is(err, budgets.ErrNoRoom) {
				t.Error(err)
			}
		})
	}
	calls.Wait()
	if len(granted) != 600 {
		t.Errorf("%d reservations of a cent fit into 600 cents", len(granted))
	}
	s.counts(budget, 0, 600)
	s.expect("area exhausted")
	for _, id := range granted {
		calls.Go(func() {
			if _, err := s.Commit(t.Context(), gateway, id, cost(1)); err != nil {
				t.Error(err)
			}
		})
	}
	calls.Wait()
	s.counts(budget, 600, 0)
	s.expect("area 80", "area 100")
}

// A call has to fit into every hard budget in which it counts, so the smallest room decides.
func TestTheSmallestRoomDecides(t *testing.T) {
	s := open(t)
	s.groups[cleo] = []string{"g-field"}
	area, group := s.budget(budgets.Area, "sales", 100), s.budget(budgets.Group, "g-field", 50)
	members := s.budget(budgets.User, "group:g-field", 20)
	reports := s.budget(budgets.Area, "sales", 1, soft)
	s.refuses(anna, 21)
	s.reserves(anna, 20)
	s.refuses(anna, 1)
	s.reserves(ben, 20)
	s.refuses(cleo, 11)
	s.reserves(cleo, 10)
	s.refuses("p-dora", 51)
	s.reserves("p-dora", 50)
	s.counts(area, 0, 100)
	s.counts(group, 0, 50)
	s.counts(members, 0, 50)
	s.counts(reports, 0, 100)
	s.reserves("p-eric", 0)
}

// A cost counts with what it really was, and only the component that reserved it says so.
func TestCommitAndRelease(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Group, "g-field", 100)
	dearer, unused := s.reserves(anna, 40), s.reserves(ben, 60)
	if _, err := s.Commit(t.Context(), "k06", dearer, cost(70)); !errors.Is(err, reservations.ErrUnknown) {
		t.Errorf("commit of another component: %v", err)
	}
	s.commits(dearer, 70)
	s.commits(dearer, 70)
	s.counts(budget, 70, 60)
	for range 2 {
		released, err := s.Release(t.Context(), gateway, unused)
		if err != nil || released.State != reservations.Released {
			t.Errorf("release: %s, %v", released.State, err)
		}
	}
	s.counts(budget, 70, 0)
	s.commits(s.reserves("s-k09", 5), 5)
	var records, cost, tokens int64
	var groups []string
	s.query("SELECT count(*), sum(cost)::bigint, sum(input_tokens + output_tokens)::bigint FROM usage", nil,
		&records, &cost, &tokens)
	s.query("SELECT groups FROM usage WHERE principal = $1 AND personal", []any{string(anna)}, &groups)
	if records != 2 || cost != 750_000 || tokens != 30 || len(groups) != 1 {
		t.Errorf("%d records over %d steps and %d tokens, with the groups %v", records, cost, tokens, groups)
	}
	if _, err := s.Find(t.Context(), wire.NewID()); !errors.Is(err, reservations.ErrUnknown) {
		t.Errorf("a reservation that does not exist: %v", err)
	}
}

// Groups cost a question to K02, so it is asked only where they matter. Without an answer nobody
// knows whether the call fits.
func TestGroupsComeFromK02(t *testing.T) {
	s := open(t)
	s.budget(budgets.Area, "sales", 100)
	s.reserves(anna, 1)
	if s.asked > 0 {
		t.Error("K02 is asked although no budget is for a group")
	}
	group := s.budget(budgets.Group, "g-field", 100)
	s.reserves("s-k09", 1)
	if s.asked > 0 {
		t.Error("K02 is asked for the groups of a service")
	}
	s.failure = errors.New("no answer")
	wish := s.wish(anna, 1)
	if _, err := s.ask(wish, "first"); !errors.Is(err, s.failure) {
		t.Errorf("without groups: %v", err)
	}
	s.counts(group, 0, 0)
	s.failure = nil
	s.reserves(anna, 1)
	s.counts(group, 0, 1)
}

// Others hear everything once, and nothing about the use of single people.
func TestWhatOthersHear(t *testing.T) {
	s := open(t)
	s.groups[cleo] = []string{"g-field"}
	s.budget(budgets.Group, "g-field", 100)
	s.budget(budgets.User, string(anna), 85)
	s.uses(anna, 85)
	s.expect("user exhausted")
	s.uses(ben, 1)
	s.expect()
	s.uses(cleo, 1)
	s.expect("group 80")
	s.uses(ben, 1)
	s.expect()
	s.refuses(ben, 13)
	s.refuses(ben, 13)
	s.expect("group exhausted")
	s.uses(ben, 12)
	s.expect("group 100")
}

// The answer of the first request is the answer of its repeat.
func TestARepeatReservesNothing(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Area, "sales", 100)
	first, again := s.wish(anna, 60), s.wish(anna, 60)
	if _, err := s.ask(first, "one"); err != nil {
		t.Fatal(err)
	}
	answer, err := s.ask(again, "one")
	if err != nil || string(answer.Raw) != `{"id":"`+string(first.ID)+`"}` {
		t.Errorf("the repeat gets %v, %v", answer, err)
	}
	s.counts(budget, 0, 60)
}

// A reservation that nobody ends gives back its room; if the call has taken place after all, its cost
// counts, even beyond the budget.
func TestALeaseEnds(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Area, "sales", 100)
	forgotten := s.reserves(anna, 100)
	s.round()
	s.refuses(anna, 1)
	s.set(s.now().Add(5 * time.Minute))
	s.round()
	s.counts(budget, 0, 0)
	s.reserves(anna, 100)
	if found, err := s.Find(t.Context(), forgotten); err != nil || found.State != reservations.Expired {
		t.Errorf("the forgotten reservation: %s, %v", found.State, err)
	}
	released, err := s.Release(t.Context(), gateway, forgotten)
	if err != nil || released.State != reservations.Expired {
		t.Errorf("its release: %s, %v", released.State, err)
	}
	s.commits(forgotten, 30)
	s.counts(budget, 30, 100)
}
