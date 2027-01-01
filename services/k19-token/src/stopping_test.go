package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// orderBulk returns the request with which K14 revokes everything in a scope.
func orderBulk(scope, target string) client.Input {
	order := map[string]string{"scope": scope, "reason": "halt"}
	if target != "" {
		order["target"] = target
	}
	return client.Input{Body: order}
}

// about returns the request for one token; a reason revokes it.
func about(id wire.ID, reason string) client.Input {
	input := client.Input{Path: map[string]string{"jti": string(id)}}
	if reason != "" {
		input.Body = map[string]string{"reason": reason}
	}
	return input
}

// expectState checks what K11 sees of a token.
func (s *stage) expectState(id wire.ID, state ledger.State, reason string) {
	s.t.Helper()
	var seen struct {
		ID     wire.ID      `json:"jti"`
		State  ledger.State `json:"state"`
		Reason string       `json:"reason"`
	}
	refused := s.call("k11", "getTokenState", about(id, ""), &seen)
	if refused != "" || seen.ID != id || seen.State != state || seen.Reason != reason {
		s.t.Errorf("token %s: %q, %+v instead of %s %s", id, refused, seen, state, reason)
	}
}

func TestAHaltRevokesTheTokensItIsAbout(t *testing.T) {
	made := start(t)
	first, second, other := made.issued("finance"), made.issued("finance"), made.issued("sales")
	var answer struct {
		Revoked int `json:"revoked"`
	}
	refused := made.call("k14", "revokeBulk", orderBulk("area", "finance"), &answer)
	if refused != "" || answer.Revoked != 2 {
		t.Fatalf("%q, %d tokens instead of 2", refused, answer.Revoked)
	}
	made.expectState(first.Claims.ID, ledger.Invalid, "halt")
	made.expectState(other.Claims.ID, ledger.Reserved, "")
	ended := []wire.ID{first.Claims.ID, second.Claims.ID}
	slices.Sort(ended)
	made.expect(fmt.Sprintf(`k19.tokens.revoked {"count":2,"reason":"halt","scope":"area","target":"finance",`+
		`"tokens":["%s","%s"]}`, ended[0], ended[1]))
	// The first entry and the first revision belong to the epoch.
	proof := made.entries("h.token.revoked", 2)
	if wanted := `{"count":2,"reason":"halt","revision":2,"scope":"area","target":"finance"}`; proof[1] != wanted {
		t.Errorf("proof %s instead of %s", proof[1], wanted)
	}
	var list struct {
		Epoch   int64     `json:"epoch"`
		Revoked []wire.ID `json:"revoked"`
	}
	refused = made.call("k20", "listRevocations", client.Input{}, &list)
	if refused != "" || !slices.Equal(list.Revoked, ended) {
		t.Errorf("a verifier that starts: %q, %v instead of %v", refused, list.Revoked, ended)
	}
	refused = made.call("k14", "revokeBulk", orderBulk("installation", ""), &answer)
	if refused != "" || answer.Revoked != 1 {
		t.Errorf("the whole installation: %q, %d more tokens", refused, answer.Revoked)
	}
	made.expectState(other.Claims.ID, ledger.Invalid, "halt")
}

func TestK11WithdrawsAToken(t *testing.T) {
	made := start(t)
	withdrawn, used := made.issued("finance"), made.issued("finance")
	if _, err := made.ledger.Use(servicetest.Run(t), used.Claims.ID, used.Claims.Parameters); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if refused := made.call("k11", "revoke", about(withdrawn.Claims.ID, "withdrawn"), nil); refused != "" {
			t.Fatal(refused)
		}
	}
	made.expectState(withdrawn.Claims.ID, ledger.Invalid, "withdrawn")
	if refused := made.call("k14", "revoke", about(used.Claims.ID, "halt"), nil); refused != "" {
		t.Fatal(refused)
	}
	made.expectState(used.Claims.ID, ledger.Consumed, "")
	made.expect(fmt.Sprintf(`k19.token.revoked {"jti":"%s","reason":"withdrawn"}`, withdrawn.Claims.ID))
	wanted := fmt.Sprintf(`{"count":1,"jti":"%s","reason":"withdrawn","revision":2,"scope":"token"}`,
		withdrawn.Claims.ID)
	if proof := made.entries("h.token.revoked", 2); len(proof) != 2 || proof[1] != wanted {
		t.Errorf("proof %s instead of %s", proof, wanted)
	}
	for name, each := range map[string]struct {
		caller string
		input  client.Input
		wanted string
	}{
		"a token nobody knows":        {"k14", about(wire.NewID(), "halt"), "invalid.not_found"},
		"a reason of another":         {"k11", about(withdrawn.Claims.ID, "halt"), "invalid.request"},
		"a reason that K14 never has": {"k14", about(withdrawn.Claims.ID, "withdrawn"), "invalid.request"},
	} {
		if refused := made.call(each.caller, "revoke", each.input, nil); refused != each.wanted {
			t.Errorf("%s: %q instead of %q", name, refused, each.wanted)
		}
	}
}

func TestARevocationDoesNotWaitForItsProof(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	made.Chain.Fail("halted.provider")
	if refused := made.call("k14", "revokeBulk", orderBulk("task", string(token.Run)), nil); refused != "" {
		t.Fatal(refused)
	}
	made.expectState(token.Claims.ID, ledger.Invalid, "halt")
	made.expect(fmt.Sprintf(`k19.tokens.revoked {"count":1,"reason":"halt","scope":"task","target":"%s",`+
		`"tokens":["%s"]}`, token.Run, token.Claims.ID))
	made.wait("a notice about the proof", func() bool {
		return strings.Contains(fmt.Sprint(made.unit.Report()), "evidence of tokens")
	})
	made.Chain.Fail("")
	made.entries("h.token.revoked", 2)
}

// K19 was updated while the entry waited, and the type has another version now.
func TestAnEntryThatHasWaitedKeepsItsVersion(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	before := len(made.Chain.Entries("h.token.revoked"))
	made.Chain.Fail("halted.provider")
	if refused := made.call("k14", "revokeBulk", orderBulk("task", string(token.Run)), nil); refused != "" {
		t.Fatal(refused)
	}
	made.execute(trusttest.Aged)
	made.Chain.Accept("h.token.revoked", 1)
	made.Chain.Fail("")
	made.entries("h.token.revoked", before+1)
	if entry := made.Chain.Entries("h.token.revoked")[before]; entry.Version != 1 {
		t.Errorf("the entry was sent with version %d", entry.Version)
	}
}

func TestMoreTokensThanOneEventCanName(t *testing.T) {
	made := start(t)
	made.issued("finance")
	made.execute(`INSERT INTO token (id, plan, step, attempt, state, has_left, expires, claims, key, request,
  content, run, reaches, seen, authorized, signed_in)
SELECT copy.id, copy.id, step, attempt, state, has_left, expires,
  jsonb_set(claims::jsonb, '{jti}', to_jsonb(copy.id))::json, key, copy.id::text, content, run, reaches, seen,
  authorized, signed_in
FROM token, (SELECT uuidv7() AS id FROM generate_series(1, 1000)) AS copy`)
	var answer struct {
		Revoked int `json:"revoked"`
	}
	refused := made.call("k14", "revokeBulk", orderBulk("tool", "erp-payments"), &answer)
	if refused != "" || answer.Revoked != 1001 {
		t.Fatalf("%q, %d tokens instead of 1001", refused, answer.Revoked)
	}
	made.wait("two events", func() bool {
		events := made.heard.all()
		return len(events) == 2 && strings.Contains(events[0], `"count":1000,`) &&
			strings.Contains(events[1], `"count":1,`)
	})
}
