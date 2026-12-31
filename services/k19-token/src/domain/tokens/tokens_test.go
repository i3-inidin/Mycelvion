package tokens_test

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

const (
	anna   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp43"
	// thumbprint is that of the key of the agent's runtime.
	thumbprint = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
)

// noon is the time of every test.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// grounds returns what a token for a payment is made from. Every limit is far away.
func grounds() tokens.Grounds {
	step := &callctx.Step{Plan: wire.NewID(), Number: 3, Attempt: 1, Target: "erp:company-01"}
	return tokens.Grounds{
		Issuer: "https://k19.example", Epoch: 7, Runtime: thumbprint, Reserved: noon.Add(time.Hour),
		Token: &callctx.Token{
			Subject: anna, Actor: &callctx.Actor{Subject: helper, Runtime: wire.NewID()}, Area: "finance",
			Delegation: wire.NewID(), Step: step, Expires: noon.Add(time.Hour).Unix(),
		},
		Decision: decisions.Decision{
			ID: wire.NewID(), Purpose: "act-on-behalf", Action: "payment.create", Tool: "erp-payments@3.2.0",
			Target: "erp:company-01", Mode: "change", Parameters: wire.SHA256([]byte("{}")), Lifetime: 180,
			Access: wire.NewID(), Reservation: wire.NewID(), Policy: "4.2", Rulebook: "9f2c",
		},
	}
}

func TestATokenSaysWhoFromTheAccessTokenAndWhatFromTheDecision(t *testing.T) {
	from := grounds()
	from.Decision.Approval = wire.NewID()
	from.RetryOf = &wire.EvidenceRef{Sequence: 12, Hash: wire.SHA256([]byte("entry"))}
	made, err := tokens.New(from, noon)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := made.Payload()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	wanted, err := json.Marshal(map[string]any{
		"iss": "https://k19.example", "jti": made.ID, "sub": anna,
		"act": map[string]any{"sub": helper, "rt": from.Token.Actor.Runtime},
		"cnf": map[string]any{"jkt": thumbprint}, "area": "finance", "purpose": "act-on-behalf",
		"del": from.Token.Delegation, "retry_of": map[string]any{"sequence": 12, "hash": from.RetryOf.Hash},
		"stp":    map[string]any{"pln": from.Token.Step.Plan, "n": 3, "att": 1, "tgt": "erp:company-01"},
		"action": "payment.create", "tool": "erp-payments@3.2.0", "target": "erp:company-01", "mode": "write",
		"params": from.Decision.Parameters,
		"decisions": map[string]any{
			"k03": from.Decision.Access, "k16": from.Decision.Reservation, "k11": from.Decision.ID,
			"approval": from.Decision.Approval,
		},
		"versions": map[string]any{"policy": "4.2", "rulebook": "9f2c"}, "epoch": 7,
		"iat": noon.Unix(), "exp": noon.Unix() + 180,
	}, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	if text, err := json.Marshal(got, json.Deterministic(true)); err != nil || string(text) != string(wanted) {
		t.Errorf("claims\n%s\ninstead of\n%s\n%v", text, wanted, err)
	}
}

func TestAnythingButTheContractIsNotSigned(t *testing.T) {
	from := grounds()
	from.Runtime = "short"
	made, err := tokens.New(from, noon)
	if err != nil {
		t.Fatal(err)
	}
	if payload, err := made.Payload(); err == nil {
		t.Errorf("%s would be signed", payload)
	}
}

// A token ends with whatever ends first, and an action needs ten seconds.
func TestATokenEndsWithTheFirstOfItsLimits(t *testing.T) {
	for name, limit := range map[string]func(from *tokens.Grounds, seconds int64){
		"action type":  func(from *tokens.Grounds, seconds int64) { from.Decision.Lifetime = seconds },
		"access token": func(from *tokens.Grounds, seconds int64) { from.Token.Expires = noon.Unix() + seconds },
		"reservation": func(from *tokens.Grounds, seconds int64) {
			from.Reserved = noon.Add(time.Duration(seconds)*time.Second + 900*time.Millisecond)
		},
	} {
		for seconds, wanted := range map[int64]int64{9: 0, 10: 10, 45: 45, 180: 180, 181: 180, 900: 180} {
			from := grounds()
			limit(&from, seconds)
			made, err := tokens.New(from, noon.Add(400*time.Millisecond))
			switch {
			case wanted == 0 && !errors.Is(err, tokens.ErrTooLate):
				t.Errorf("%s in %d seconds: %v", name, seconds, err)
			case wanted > 0 && (err != nil || made.Expires-made.IssuedAt != wanted):
				t.Errorf("%s in %d seconds: %d seconds, %v", name, seconds, made.Expires-made.IssuedAt, err)
			}
		}
	}
}

func TestATokenIsReachedByEverythingItDependsOn(t *testing.T) {
	from, run := grounds(), wire.NewID()
	from.Token.Actor.Actor = &callctx.Actor{Subject: ben}
	made, err := tokens.New(from, noon)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, each := range made.Reaches(run, ben) {
		got = append(got, each.String())
	}
	slices.Sort(got)
	wanted := []string{
		"installation:", "token:" + string(made.ID), "area:finance", "principal:" + string(anna),
		"principal:" + string(ben), "agent:" + string(helper), "runtime:" + string(from.Token.Actor.Runtime),
		"delegation:" + string(from.Token.Delegation), "plan:" + string(from.Token.Step.Plan),
		"task:" + string(run), "action_type:payment.create", "tool:erp-payments", "tool:erp-payments@3.2.0",
	}
	slices.Sort(wanted)
	if got = slices.Compact(got); !slices.Equal(got, wanted) {
		t.Errorf("reached by %q instead of %q", got, wanted)
	}
}
