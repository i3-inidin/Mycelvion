package desk

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// retesting is a rule that sends an agent to its tests again after the first block.
func retesting() rules.InForce {
	return rules.InForce{Version: 1, Setting: rules.Setting{State: rules.Active, Rule: rules.Rule{
		ID: "retesting", Pattern: rules.Pattern{Kind: signals.GuardianBlock, Threshold: 1, WindowHours: 24},
		Severity: rules.High, Consequences: []rules.Consequence{rules.Revalidate},
	}}}
}

// revalidating returns a ledger with an incident whose agent has to pass its tests again, and the work.
func revalidating(t *testing.T) (kept *memory, ask, check Work) {
	t.Helper()
	kept = &memory{rules: []rules.InForce{retesting()}}
	if err := NewIntake(kept, known, hourly).Take(t.Context(), block("mail.send", time.Now())); err != nil {
		t.Fatal(err)
	}
	if len(kept.planned) != 2 || kept.planned[0].Duty != AskBlock || kept.planned[1].Duty != CheckBlock {
		t.Fatalf("planned %+v", kept.planned)
	}
	return kept, kept.planned[0], kept.planned[1]
}

// done lets work be done that must not fail.
func done(t *testing.T, duties *Duties, kept *memory, work Work) Result {
	t.Helper()
	result, err := duties.Do(t.Context(), kept, work)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestAnAgentIsBlockedWhenK04HasSaidSo(t *testing.T) {
	kept, ask, check := revalidating(t)
	taking := NewIntake(kept, known, hourly)
	done(t, NewDuties(taking, nil), kept, ask)
	block, _ := kept.state(t, ask)
	if block.State != incidents.Requested || block.Entry != registered || block.Target != string(agent) {
		t.Fatalf("asked for %+v", block)
	}
	about := kept.steps[0].Incident.ID
	for _, one := range []struct {
		said  Admission
		state incidents.State
		block incidents.Progress
	}{
		{Admission{Entry: registered, Blocked: true, Incident: about}, incidents.Revalidating, incidents.Done},
		{Admission{Entry: wire.NewID(), Over: true}, incidents.Revalidating, incidents.Done},
		{Admission{Entry: registered, Over: true}, incidents.Acknowledged, incidents.Ended},
	} {
		if err := taking.Admitted(t.Context(), one.said); err != nil {
			t.Fatal(err)
		}
		now, _ := kept.Incident(t.Context(), about)
		if block, _ = kept.state(t, ask); now.State != one.state || block.State != one.block {
			t.Errorf("after %+v: %s, %+v", one.said, now.State, block)
		}
	}
	before := len(kept.steps)
	if done(t, NewDuties(taking, nil), kept, check); len(kept.steps) != before {
		t.Errorf("the check has changed something: %+v", kept.steps[before:])
	}
}

func TestARevalidationThatIsNotConfirmedHasFailed(t *testing.T) {
	kept, ask, check := revalidating(t)
	taking := NewIntake(kept, known, hourly)
	duties := NewDuties(taking, nil)
	done(t, duties, kept, ask)
	done(t, duties, kept, check)
	block, failures := kept.state(t, ask)
	if block.State != incidents.Failed || block.Code != notConfirmed || failures != 1 {
		t.Errorf("block %+v, %d failures", block, failures)
	}
	about := kept.steps[0].Incident.ID
	late := Admission{Entry: registered, Blocked: true, Incident: about}
	if err := taking.Admitted(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	if block, _ = kept.state(t, ask); block.State != incidents.Done || block.Code != "" {
		t.Errorf("after a late answer: %+v", block)
	}
}

func TestAnAgentWithoutAnEntryCannotBeBlocked(t *testing.T) {
	kept, ask, _ := revalidating(t)
	result := done(t, NewDuties(NewIntake(kept, register(nil), hourly), nil), kept, ask)
	if result.Again == 0 || result.Reason == nil {
		t.Errorf("without an answer of K02: %+v", result)
	}
	done(t, NewDuties(NewIntake(kept, register{}, hourly), nil), kept, ask)
	if block, failures := kept.state(t, ask); block.State != incidents.Failed || block.Code != noEntry ||
		failures != 1 {
		t.Errorf("block %+v, %d failures", block, failures)
	}
}
