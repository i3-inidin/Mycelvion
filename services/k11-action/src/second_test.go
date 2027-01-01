// The second attempt at an action whose outcome nobody knows (K11 LLD 2.4, 3.1 and 3.5).

package main

import "testing"

// Two versions of a tool are admitted. The first one does the same request only once. The other one does not know
// its key, so it must not get what the first one may have done.
func TestTheSecondAttemptUsesTheSameVersion(t *testing.T) {
	s := start(t)
	once := s.gateway("1.6.0", map[string]any{"outcome": map[string]any{
		"guarantee": "idempotent", "idempotency_header": "Idempotency-Key",
	}})
	first := s.first()
	declared := s.allowed(first, with(first.mail(lunch), "tool", once))
	s.mail.Say(map[string]any{"state": "unresolved"})
	if lost, refused := s.execute(first, sending(declared, lunch)); refused != "" || lost.State != "unresolved" {
		t.Fatalf("%q, %+v", refused, lost)
	}
	ended, _ := s.about(first, "getDeclaration", declared.ID)
	s.agree()

	second := s.second(first)
	again := with(second.mail(lunch), "retry_of", ended.StepEvidence)
	if _, refused := s.declare(second, again); refused != "forbidden.step" {
		t.Errorf("with the other version: %q", refused)
	}
	repeated := s.allowed(second, with(again, "tool", once))
	if made, refused := s.execute(second, sending(repeated, lunch)); refused != "" || made.State != "done" {
		t.Errorf("%q, %+v", refused, made)
	}
	sent := s.mail.Sent()
	if len(sent) != 2 || sent[0].Key == "" || sent[0].Key != sent[1].Key || sent[1].Connection.Version != "1.6.0" {
		t.Errorf("the adapter has got %+v", sent)
	}
}
