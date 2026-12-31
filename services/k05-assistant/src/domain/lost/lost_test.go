// Tests of the search for questions that have no end.

package lost_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/lost"
)

// begin is the time until which the store knows that all questions have their end.
var begin = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// chain is an evidence chain and the store beside it.
type chain struct {
	questions []lost.Question
	// ends has the entries of questions with an end, and written those whose end was written here.
	ends, written []string
	settled       time.Time
	// fault is for the end of the question that it names, or for the part with this name.
	fault string
}

var errFault = errors.New("out of order")

// at returns the fault of a part.
func (c *chain) at(part string) error {
	if c.fault == part {
		return errFault
	}
	return nil
}

func (c *chain) Settled(context.Context) (time.Time, error) { return c.settled, c.at("settled") }

func (c *chain) Settle(_ context.Context, until time.Time) error {
	if err := c.at("settle"); err != nil {
		return err
	}
	c.settled = until
	return nil
}

func (c *chain) Questions(_ context.Context, since time.Time, take func(lost.Question)) error {
	for _, each := range c.questions {
		if !each.Asked.Before(since) {
			take(each)
		}
	}
	return c.at("questions")
}

func (c *chain) Ends(_ context.Context, _ time.Time, take func(string)) error {
	for _, each := range c.ends {
		take(each)
	}
	return c.at("ends")
}

func (c *chain) Lost(_ context.Context, question lost.Question) error {
	if err := c.at(question.Entry); err != nil {
		return err
	}
	c.ends, c.written = append(c.ends, question.Entry), append(c.written, question.Entry)
	return nil
}

// asked returns a chain with questions, each a minute after the one before; "b" has its end.
func asked() *chain {
	made := &chain{settled: begin, ends: []string{"b"}}
	for minute, entry := range []string{"a", "b", "c", "d"} {
		made.questions = append(made.questions, lost.Question{
			Entry: entry, Asked: begin.Add(time.Duration(minute) * time.Minute),
		})
	}
	return made
}

// round runs a round so many minutes after the beginning.
func (c *chain) round(minutes int) (int, error) {
	finder := lost.New(c, c)
	finder.Now = func() time.Time { return begin.Add(time.Duration(minutes) * time.Minute) }
	return finder.Round(context.Background())
}

func TestOnlyOldQuestionsWithoutAnEndAreLost(t *testing.T) {
	made := asked()
	for _, each := range []struct {
		minutes, found int
		written        []string
	}{
		{10, 0, nil}, // The first one could still get its end.
		{12, 1, []string{"a"}},
		{12, 0, []string{"a"}},
		{14, 2, []string{"a", "c", "d"}},
		{60, 0, []string{"a", "c", "d"}},
	} {
		found, err := made.round(each.minutes)
		if err != nil || found != each.found || !slices.Equal(made.written, each.written) {
			t.Errorf("after %d minutes %d are lost, %v; ended: %v", each.minutes, found, err, made.written)
		}
	}
	if want := begin.Add(50 * time.Minute); !made.settled.Equal(want) {
		t.Errorf("all have their end until %s, not %s", made.settled, want)
	}
}

// The unit says why questions stay without their end, until a round has gone through.
func TestAFaultStandsUntilARoundHasSucceeded(t *testing.T) {
	made := asked()
	finder := lost.New(made, made)
	finder.Now = func() time.Time { return begin.Add(time.Hour) }
	for _, fault := range []string{"", "ends", "a", ""} {
		made.fault = fault
		_, err := finder.Round(t.Context())
		if said := finder.Fault(); (fault != "") != errors.Is(said, errFault) || !errors.Is(err, said) {
			t.Errorf("with a fault in %q the round ends with %v, and the notice is %v", fault, err, said)
		}
		made.settled = begin
		made.ends = made.ends[:1]
	}
}

// What a round has not done, the next one does, and nothing twice.
func TestARoundThatFailsIsRepeated(t *testing.T) {
	for _, fault := range []string{"settled", "questions", "ends", "a", "c", "settle"} {
		made := asked()
		made.fault = fault
		if _, err := made.round(60); !errors.Is(err, errFault) || !made.settled.Equal(begin) {
			t.Errorf("with a fault in %q the round ends with %v, and all is done until %s", fault, err, made.settled)
		}
		made.fault = ""
		if _, err := made.round(60); err != nil || !slices.Equal(made.written, []string{"a", "c", "d"}) {
			t.Errorf("after a fault in %q the ends are %v, %v", fault, made.written, err)
		}
	}
}
