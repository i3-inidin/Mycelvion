package desk

import (
	"errors"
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

func TestAnAgentThatK04RightlyDoesNotBlockIsNoFailure(t *testing.T) {
	for _, one := range []struct {
		says     registry
		code     string
		failures int
	}{
		{registry{register: known, standing: Standing{Idle: true}}, notAdmitted, 0},
		{registry{register: known, standing: Standing{Outside: true}}, noTests, 0},
		{registry{register: known}, notConfirmed, 1},
		{registry{register: known, err: errors.New("no answer")}, notConfirmed, 1},
	} {
		kept, ask, check := revalidating(t)
		done(t, NewDuties(NewIntake(kept, known, hourly), nil), kept, ask)
		done(t, NewDuties(NewIntake(kept, one.says, hourly), nil), kept, check)
		block, failures := kept.state(t, ask)
		if block.State != incidents.Failed || block.Code != one.code || failures != one.failures {
			t.Errorf("K04 says %+v, %v: %+v, %d failures", one.says.standing, one.says.err, block, failures)
		}
	}
}

func TestK04IsAskedOnlyForWhatItCanBlock(t *testing.T) {
	kept, ask, check := revalidating(t)
	suspended := registry{register: known, standing: Standing{Idle: true}}
	duties := NewDuties(NewIntake(kept, suspended, hourly), nil)
	done(t, duties, kept, ask)
	if block, failures := kept.state(t, ask); block.State != incidents.Failed || block.Code != notAdmitted ||
		failures != 0 {
		t.Errorf("a suspended agent: %+v, %d failures", block, failures)
	}
	before := len(kept.steps)
	if done(t, duties, kept, check); len(kept.steps) != before {
		t.Errorf("the check has changed something: %+v", kept.steps[before:])
	}
	kept, ask, _ = revalidating(t)
	silent := registry{register: known, err: errors.New("no answer")}
	done(t, NewDuties(NewIntake(kept, silent, hourly), nil), kept, ask)
	if block, _ := kept.state(t, ask); block.State != incidents.Requested || block.Entry != registered {
		t.Errorf("without an answer of K04: %+v", block)
	}
}

func TestAnIncidentLeadsToOneRevalidation(t *testing.T) {
	incident := incidents.Incident{State: incidents.Acknowledged, Subject: signals.Subject{Agent: agent}}
	for state, allowed := range map[incidents.Progress]bool{
		incidents.Requested: false, incidents.Done: false, incidents.Ended: false, incidents.Failed: true,
	} {
		incident.Consequences = []incidents.Taken{{ID: wire.NewID(), Consequence: rules.Revalidate, State: state}}
		if _, _, again := incident.Revalidate(noon); again != allowed {
			t.Errorf("after one that is %s: %t", state, again)
		}
	}
}

func TestALateAnswerIsForTheLastRequest(t *testing.T) {
	kept, ask, check := revalidating(t)
	taking := NewIntake(kept, known, hourly)
	duties := NewDuties(taking, nil)
	done(t, duties, kept, ask)
	done(t, duties, kept, check)
	about := kept.steps[0].Incident.ID
	failed, err := kept.Incident(t.Context(), about)
	if err != nil {
		t.Fatal(err)
	}
	next, change, _ := failed.Revalidate(noon)
	if err := kept.Change(t.Context(), next, []incidents.Change{change}); err != nil {
		t.Fatal(err)
	}
	again := Work{Duty: AskBlock, About: change.Taken.ID}
	done(t, duties, kept, again)
	late := Admission{Entry: registered, Blocked: true, Incident: about}
	if err := taking.Admitted(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	first, _ := kept.state(t, ask)
	second, _ := kept.state(t, again)
	if first.State != incidents.Failed || second.State != incidents.Done {
		t.Errorf("the first %+v, the second %+v", first, second)
	}
	before := len(kept.steps)
	if done(t, duties, kept, Work{Duty: CheckBlock, About: again.About}); len(kept.steps) != before {
		t.Errorf("the check has changed something: %+v", kept.steps[before:])
	}
}
