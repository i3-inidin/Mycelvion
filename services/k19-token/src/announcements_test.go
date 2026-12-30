package main

import (
	"context"
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// proof is the entry that an event of K02 names.
var proof = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("an entry"))}

// speaker is K02 or K18 as far as its events go.
type speaker struct {
	stage *stage
	bus   *events.Bus
}

// speaker starts the component with these events.
func (s *stage) speaker(own *contract.Contract) *speaker {
	s.t.Helper()
	made := &speaker{stage: s}
	_, err := unittest.Run(s.t, s.Installation, own.Component(), s.carrier.Settings(),
		func(_ context.Context, base *unit.Base) (err error) {
			made.bus, err = events.Connect(base, own)
			return err
		})
	if err != nil {
		s.t.Fatal(err)
	}
	return made
}

// say publishes an event.
func (s *speaker) say(kind string, data map[string]any) {
	s.stage.t.Helper()
	event, err := s.bus.New(wire.NewID(), kind, data)
	if err != nil {
		s.stage.t.Fatal(err)
	}
	s.stage.wait("a connection for "+kind, func() bool {
		return s.bus.Publish(s.stage.t.Context(), event) == nil
	})
}

func TestTokensEndWithWhatTheyDependOn(t *testing.T) {
	made := start(t)
	identity, operations := made.speaker(announcements.Identity), made.speaker(announcements.Operations)
	other := made.issued("finance")
	for reason, say := range map[string]func(token ledger.Token){
		"delegation_revoked": func(token ledger.Token) {
			identity.say("k02.delegation.revoked", map[string]any{
				"delegation": token.Claims.Delegation, "reason": "delegator", "evidence": proof,
			})
		},
		"runtime_stopped": func(token ledger.Token) {
			identity.say("k02.runtime.stopped", map[string]any{
				"runtime": token.Claims.Actor.Runtime, "reason": "killed", "evidence": proof,
			})
		},
		"plan_closed": func(token ledger.Token) {
			identity.say("k02.task-plan.closed", map[string]any{
				"plan": token.Claims.Step.Plan, "state": "failed", "evidence": proof,
			})
		},
		"identity_revoked": func(token ledger.Token) {
			identity.say("k02.revocation", map[string]any{
				"kind": "delegation", "id": token.Claims.Delegation,
				"revoked_before": wire.At(time.Now().Add(time.Second)),
			})
		},
		"key_locked": func(token ledger.Token) {
			operations.say("k18.key.locked", map[string]any{"key": token.Key, "reason": "compromise"})
		},
	} {
		token := made.issued("finance")
		say(token)
		made.wait("the verifiers hear why: "+reason, func() bool {
			heard := strings.Join(made.heard.all(), "\n")
			return strings.Contains(heard, `"reason":"`+reason+`"`) && strings.Contains(heard, string(token.Claims.ID))
		})
		made.expectState(token.Claims.ID, ledger.Invalid, reason)
	}
	made.expectState(other.Claims.ID, ledger.Reserved, "")
	made.entries("h.token.revoked", 6)
}

func TestAStepOfAClosedPlanGetsNoToken(t *testing.T) {
	made := start(t)
	made.agree()
	step := agentStep(1)
	body := made.decide(step, nil)
	made.speaker(announcements.Identity).say("k02.task-plan.closed", map[string]any{
		"plan": step.Step.Plan, "state": "closed", "evidence": proof,
	})
	// Nothing ends, so nobody hears of it. The ledger has it, because the access token is still valid.
	made.wait("the revocation in the ledger", func() bool {
		var count int
		err := made.query("SELECT count(*) FROM revocation WHERE reason = 'plan_closed'", &count)
		return err == nil && count == 1
	})
	issued, refused := made.issue(step, "too late", body)
	if refused != "conflict.token_state" || issued.Token != "" || made.left() != 0 {
		t.Errorf("%q, and %d tokens have left", refused, made.left())
	}
}

func TestAfterARestoreNoTokenFromBeforeWorks(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	operations := made.speaker(announcements.Operations)
	for _, step := range []string{
		"started", "destruction_list_applied", "tokens_revoked", "chain_checked", "completed",
	} {
		operations.say("k18.restore", map[string]any{"backup": "nightly", "step": step})
	}
	made.wait("a new epoch", func() bool { return len(made.heard.all()) > 0 })
	made.expectUse("a token from before", token.Claims.ID, payment, "conflict.token_state")
	made.expectState(token.Claims.ID, ledger.Invalid, "restore")
	var list struct {
		Epoch int64 `json:"epoch"`
	}
	if refused := made.call("k20", "listRevocations", client.Input{}, &list); refused != "" {
		t.Fatal(refused)
	}
	fresh := made.issued("finance")
	if list.Epoch <= token.Claims.Epoch || fresh.Claims.Epoch != list.Epoch {
		t.Errorf("epoch %d after %d, and a new token has %d", list.Epoch, token.Claims.Epoch, fresh.Claims.Epoch)
	}
	made.expectUse("a token from after it", fresh.Claims.ID, payment, "")
	if heard := made.heard.all(); len(heard) != 1 || !strings.HasPrefix(heard[0], "k19.epoch.changed ") {
		t.Errorf("the verifiers hear %q", heard)
	}
}

// What the description leaves out, the unit may not follow, and it would only see that at work.
func TestTheDescriptionNamesWhatTheUnitFollows(t *testing.T) {
	text, err := os.ReadFile("../unit.json")
	if err != nil {
		t.Fatal(err)
	}
	var described struct {
		Follows []struct {
			Contract string `json:"contract"`
			Subject  string `json:"subject"`
		} `json:"follows"`
	}
	if err := json.Unmarshal(text, &described); err != nil {
		t.Fatal(err)
	}
	var named, followed []string
	for _, each := range described.Follows {
		named = append(named, each.Contract+" "+each.Subject)
	}
	for _, each := range announcements.Followed {
		followed = append(followed, each.Provider.Name+" "+each.Subject)
	}
	if !slices.Equal(named, followed) {
		t.Errorf("unit.json names %q, and the unit follows %q", named, followed)
	}
}
