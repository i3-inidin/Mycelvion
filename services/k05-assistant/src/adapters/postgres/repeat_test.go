// Tests of what a restored database repeats, when that does not go through at once (K05 LLD 3.2).

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

var errBroken = errors.New("the chain does not answer any more")

// past is an evidence chain that says which conversations were destroyed, one every day.
type past struct {
	endings.Chain

	first time.Time
	gone  []wire.ID
	// then happens after the first entry was taken.
	then func() error
}

// Endings implements endings.Chain.
func (p *past) Endings(
	_ context.Context, since time.Time, take func(ending endings.Ending, destroyed bool) error,
) error {
	for index, id := range p.gone {
		if p.first.AddDate(0, 0, index).Before(since) {
			continue
		}
		if err := take(endings.Ending{Conversation: id, Reason: endings.Person, Recorded: true}, true); err != nil {
			return err
		}
		if then := p.then; then != nil {
			p.then = nil
			if err := then(); err != nil {
				return err
			}
		}
	}
	return nil
}

// restore returns a database from ten days ago, and a chain that has destroyed its two conversations since.
func restore(t *testing.T) (*stage, *past) {
	t.Helper()
	stage := open(t)
	first, _ := stage.ask(anna, "", "Destroyed first?")
	second, _ := stage.ask(anna, "", "Destroyed later?")
	stage.execute("UPDATE replay SET known = now() - interval '10 days'")
	return stage, &past{first: time.Now().AddDate(0, 0, -9), gone: []wire.ID{first, second}}
}

// repeat repeats what the chain says, as an instance does at its start, and expects nothing to be left.
func (s *stage) repeat(chain endings.Chain) {
	s.t.Helper()
	if _, err := endings.New(s.Store, nil, chain, time.Hour).Repeat(s.ctx); err != nil {
		s.t.Fatal(err)
	}
	if left := s.count("SELECT count(*) FROM conversation"); left != 0 {
		s.t.Errorf("%d conversations are readable that were destroyed", left)
	}
}

func TestARepetitionThatBreaksOffBeginsAgain(t *testing.T) {
	stage, chain := restore(t)
	chain.then = func() error { return errBroken }
	finisher := endings.New(stage.Store, nil, chain, time.Hour)
	if _, err := finisher.Repeat(stage.ctx); !errors.Is(err, errBroken) || finisher.Repeated() == nil {
		t.Fatalf("a chain that breaks off gives %v, and then %v", err, finisher.Repeated())
	}
	stage.repeat(chain)
}

func TestAnInstanceThatStartsMeanwhileRepeatsAsWell(t *testing.T) {
	stage, chain := restore(t)
	chain.then = func() error {
		stage.repeat(chain)
		return nil
	}
	stage.repeat(chain)
	if known, err := stage.Known(stage.ctx); err != nil || time.Since(known) > time.Hour {
		t.Errorf("afterwards the next start would begin at %s, %v", known, err)
	}
}
