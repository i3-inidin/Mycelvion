// Tests of the rules: who can do what in which state.

package holds

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	lena wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	lars wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// proposed returns a hold that Lena has proposed.
func proposed(t *testing.T) Hold {
	t.Helper()
	made, err := Hold{ID: wire.NewID()}.Propose(lena, noon)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// step is a decision with what has to come of it.
type step struct {
	decision Decision
	by       wire.Pseudonym
	state    State
	err      error
}

// run takes the steps one after the other.
func run(t *testing.T, hold Hold, steps ...step) Hold {
	t.Helper()
	for index, each := range steps {
		order := Order{Decision: each.decision, By: each.by, Justification: "because"}
		next, err := hold.Decide(order, noon.AddDate(0, 0, index+1))
		if !errors.Is(err, each.err) || next.State != each.state {
			t.Fatalf("step %d, %s: %s, %v, not %s, %v", index, each.decision, next.State, err, each.state, each.err)
		}
		hold = next
	}
	return hold
}

func TestTwoPeopleSetAndReleaseAHold(t *testing.T) {
	hold := run(
		t, proposed(t),
		step{Confirm, lena, Proposed, ErrSecondPerson},
		step{Confirm, lars, Active, nil},
		step{ProposeRelease, lars, ReleaseProposed, nil},
		step{ConfirmRelease, lars, ReleaseProposed, ErrSecondPerson},
		step{ConfirmRelease, lena, Released, nil},
	)
	if !hold.Since.Equal(noon.AddDate(0, 0, 2)) {
		t.Errorf("it holds since %s", hold.Since)
	}
	if len(hold.Steps) != 4 || hold.Last().Change != Release || hold.Last().By != lena {
		t.Errorf("history %+v", hold.Steps)
	}
}

func TestADecisionHasToFitTheState(t *testing.T) {
	fits := map[State]map[Decision]bool{
		Proposed:        {Confirm: true, Reject: true},
		Active:          {ProposeRelease: true},
		ReleaseProposed: {ConfirmRelease: true, Reject: true},
	}
	for _, state := range []State{Proposed, Active, ReleaseProposed, Released, Rejected} {
		for _, decision := range []Decision{Confirm, Reject, ProposeRelease, ConfirmRelease} {
			hold := proposed(t)
			hold.State = state
			_, err := hold.Decide(Order{Decision: decision, By: lars}, noon)
			if fits[state][decision] != (err == nil) || err != nil && !errors.Is(err, ErrState) {
				t.Errorf("%s in state %s: %v", decision, state, err)
			}
		}
	}
}

// Whoever proposed something can take it back. A hold whose release is refused has been looked at.
func TestARejectedReleaseKeepsTheHold(t *testing.T) {
	run(t, proposed(t), step{Reject, lena, Rejected, nil})
	hold := run(
		t, proposed(t),
		step{Confirm, lars, Active, nil},
		step{ProposeRelease, lena, ReleaseProposed, nil},
		step{Reject, lena, Active, nil},
	)
	if wanted := noon.AddDate(0, 6, 3); !hold.ReviewDue.Equal(wanted) {
		t.Errorf("the next review is on %s instead of %s", hold.ReviewDue, wanted)
	}
	if !hold.Since.Equal(noon.AddDate(0, 0, 1)) {
		t.Errorf("it holds since %s", hold.Since)
	}
}

func TestAReviewIsInTheFuture(t *testing.T) {
	if made := proposed(t); !made.ReviewDue.Equal(noon.AddDate(0, 6, 0)) {
		t.Errorf("without a wish the review is on %s", made.ReviewDue)
	}
	wish := noon.AddDate(1, 0, 0)
	if made, err := (Hold{ReviewDue: wish}).Propose(lena, noon); err != nil || !made.ReviewDue.Equal(wish) {
		t.Errorf("the review is on %s, %v", made.ReviewDue, err)
	}
	if _, err := (Hold{ReviewDue: noon}).Propose(lena, noon); !errors.Is(err, ErrReview) {
		t.Errorf("a review that is over: %v", err)
	}
}
