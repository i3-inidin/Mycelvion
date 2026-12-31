// What people learn from the events of other components (K01 LLD 5.1).

package main

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/notices"
)

// written is the entry in the evidence chain that an event names.
var written = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("an entry"))}

// publish sends an event as another component does.
func (h *hearing) publish(own *contract.Contract, workload, subject, kind string, content map[string]any) {
	h.t.Helper()
	content["evidence"] = written
	event, err := events.New(own, "test/"+workload, wire.NewID(), kind, content)
	if err != nil {
		h.t.Fatal(err)
	}
	text, err := json.Marshal(event)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.carrier.Connect(h.t, workload).Publish(h.t.Context(), subject, text); err != nil {
		h.t.Fatal(err)
	}
}

// incident sends what K21 says about an incident.
func (h *hearing) incident(kind string, incident wire.ID, more map[string]any) {
	h.t.Helper()
	content := map[string]any{"incident": incident, "kind": "guardian_block", "severity": "high", "area": "default"}
	for name, value := range more {
		content[name] = value
	}
	h.publish(notices.Incidents, "k21", notices.IncidentSubject, kind, content)
}

// notified returns a consequence that asks K01 to tell somebody.
func notified(people []wire.Pseudonym, operations bool) map[string]any {
	return map[string]any{
		"consequence": "notify", "state": "requested", "id": wire.NewID(), "people": people, "operations": operations,
	}
}

// reads waits until the person finds a list with a text in it, or without it.
func (h *hearing) reads(part string, there bool) {
	h.t.Helper()
	last := ""
	if !awaited(func() bool {
		response, text := h.open(http.MethodGet, "/api/v1/me/messages")
		last = text
		return response.StatusCode == http.StatusOK && strings.Contains(text, part) == there
	}) {
		h.t.Errorf("%s in the list, expected %t: %s", part, there, last)
	}
}

// The person is the last of three with the role, so K01 has to ask K02 for a second page.
func TestAnIncidentReachesWhoAnswersForIt(t *testing.T) {
	hearing := hear(t)
	hearing.signIn("default")
	hearing.kernel.Issuer.Group("incident-admins", "default",
		"p-01h2xcejqtf2nbrexx3vqjhp31", "p-01h2xcejqtf2nbrexx3vqjhp32", person)
	asOwner, asRole := wire.NewID(), wire.NewID()
	hearing.incident("k21.incident.consequence", asOwner, notified([]wire.Pseudonym{person}, false))
	hearing.incident("k21.incident.consequence", asRole, notified([]wire.Pseudonym{}, true))
	hearing.reads(`"about":"`+string(asOwner)+`"`, true)
	hearing.reads(`"about":"`+string(asRole)+`"`, true)
	hearing.reads(`"severity":"high"`, true)
	hearing.incident("k21.incident.closed", asOwner, map[string]any{"resolution": "fixed"})
	hearing.reads(`"about":"`+string(asOwner)+`"`, false)
	hearing.reads(`"about":"`+string(asRole)+`"`, true)
}

func TestAPersonLearnsHowTheirRequestHasEnded(t *testing.T) {
	hearing := hear(t)
	hearing.signIn("default")
	refused := hearing.privacy.Open(t, privacy.Rectification, person)
	hearing.privacy.Confirmed(t, refused, 1)
	hearing.privacy.Reject(t, refused)
	hearing.reads(`"about":"`+string(refused)+`"`, true)
	hearing.reads(`"outcome":"rejected"`, true)
	done := hearing.privacy.Open(t, privacy.Access, person)
	hearing.privacy.Confirmed(t, done, 1)
	hearing.privacy.Complete(t, done)
	hearing.reads(`"outcome":"completed"`, true)
}

func TestNothingWaitsForWhoHasLeft(t *testing.T) {
	hearing := hear(t)
	given := told(person)
	hearing.sends(given, "one")
	hearing.publish(notices.Persons, "k02", notices.PersonSubject, "k02.person.deprovisioned", map[string]any{
		"person": person, "revoked_before": wire.Now(),
	})
	if !awaited(func() bool {
		found, reason := hearing.sends(told(person), string(wire.NewID()))
		return found == numbers{Undeliverable: 1} && reason == ""
	}) {
		t.Error("messages for somebody who has left still wait")
	}
	about := client.Input{Path: map[string]string{"message": string(given["id"].(wire.ID))}}
	if found, reason := hearing.asks("getMessages", about); found != (numbers{Undeliverable: 1}) || reason != "" {
		t.Errorf("what waited before is %+v, %q", found, reason)
	}
}
