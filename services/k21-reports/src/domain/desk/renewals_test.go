package desk

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
)

const day = 24 * time.Hour

func (r register) Keepers(_ context.Context, entry wire.ID) (incidents.Answerable, error) {
	if r == nil || entry != registered {
		return incidents.Answerable{}, errors.New("no answer")
	}
	return r[string(agent)], nil
}

func (m *memory) Extend(_ context.Context, term Term) (bool, error) {
	if before, found := m.terms[term.Entry]; found && !term.Ends.After(before.Ends) {
		return false, nil
	}
	made := map[wire.ID]Term{term.Entry: term}
	for entry, before := range m.terms {
		if entry != term.Entry {
			made[entry] = before
		}
	}
	m.terms = made
	return true, nil
}

func (m *memory) Forget(_ context.Context, admission wire.ID) (bool, error) {
	before := len(m.terms)
	m.terms = maps.Clone(m.terms)
	maps.DeleteFunc(m.terms, func(_ wire.ID, each Term) bool { return each.Admission == admission })
	return len(m.terms) < before, nil
}

func (m *memory) Term(_ context.Context, admission wire.ID) (*Term, error) {
	for _, each := range m.terms {
		if each.Admission == admission {
			return &each, nil
		}
	}
	return nil, nil
}

// lasting tells an intake until when an admission lasts.
func lasting(t *testing.T, taking *Intake, term Term) {
	t.Helper()
	if err := taking.Lasts(t.Context(), term); err != nil {
		t.Fatal(err)
	}
}

func TestAnAdmissionHasToBeRenewed(t *testing.T) {
	kept := &memory{}
	taking := NewIntake(kept, known, Times{Renewal: 30 * day})
	first := Term{Admission: wire.NewID(), Entry: registered, Ends: noon.Add(180 * day)}
	second := Term{Admission: wire.NewID(), Entry: registered, Ends: noon.Add(360 * day)}
	lasting(t, taking, first)
	lasting(t, taking, first)
	if !slices.Equal(kept.planned, []Work{{Duty: AskRenewal, About: first.Admission}}) {
		t.Fatalf("planned %+v", kept.planned)
	}
	work := kept.planned[0]
	silent := NewDuties(NewIntake(kept, register(nil), hourly), nil)
	if result := done(t, silent, kept, work); result.Again == 0 || result.Reason == nil || len(kept.owed) != 0 {
		t.Errorf("without an answer of K04: %+v, owed %+v", result, kept.owed)
	}
	done(t, NewDuties(taking, nil), kept, work)
	if len(kept.owed) != 1 || kept.owed[0].Reference != string(registered) || kept.owed[0].Incident != "" ||
		!slices.Equal(kept.owed[0].Owners, []wire.Pseudonym{anna}) || !kept.owed[0].Due.Equal(first.Ends) {
		t.Errorf("owed %+v", kept.owed)
	}
	lasting(t, taking, second)
	if err := taking.Withdrawn(t.Context(), first.Admission, registered); err != nil {
		t.Fatal(err)
	}
	if found := kept.states(); !slices.Equal(found, []string{"renew_admission met"}) || len(kept.terms) != 1 {
		t.Errorf("after the renewal: %q, %+v", found, kept.terms)
	}
}

func TestNobodyRenewsWhatIsWithdrawn(t *testing.T) {
	kept := &memory{}
	taking := NewIntake(kept, known, Times{Renewal: 30 * day})
	term := Term{Admission: wire.NewID(), Entry: registered, Ends: noon.Add(180 * day)}
	lasting(t, taking, term)
	if err := taking.Withdrawn(t.Context(), term.Admission, registered); err != nil {
		t.Fatal(err)
	}
	if done(t, NewDuties(taking, nil), kept, kept.planned[0]); len(kept.owed) != 0 {
		t.Errorf("owed %+v", kept.owed)
	}
}
