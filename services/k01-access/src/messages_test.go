// What components tell people (K01 LLD 5.1), from the inner door to the browser.

package main

import (
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

// told is a message of a workflow to a person, in the form of sendMessages.
func told(who wire.Pseudonym) map[string]any {
	return map[string]any{
		"id": wire.NewID(), "kind": "message", "area": "default", "workflow": "onboarding", "run": wire.NewID(),
		"recipients": []wire.Pseudonym{who}, "language": "en", "until": wire.At(time.Now().Add(time.Hour)),
		"texts": map[string]any{
			"de": map[string]string{"subject": "Willkommen", "text": "Schön, dass Sie da sind."},
			"en": map[string]string{"subject": "Welcome", "text": "Good to have you here."},
		},
	}
}

// numbers says for how many people a message is where.
type numbers struct {
	Queued        int `json:"queued"`
	Delivered     int `json:"delivered"`
	Undeliverable int `json:"undeliverable"`
	Expired       int `json:"expired"`
	Withdrawn     int `json:"withdrawn"`
}

// asks lets K07 call an operation of the queue, and returns the numbers in the answer, or the reason with
// which K01 refuses.
func (e *entrance) asks(operation string, input client.Input) (found numbers, reason string) {
	e.t.Helper()
	calls := e.kernel.Client("k07", client.Provider{
		Workload: "k01", Address: e.unit.Address(), Contract: api.Internal,
	}, nil)
	ctx, cancel := callctx.With(e.t.Context(), callctx.NewCall("system.messages"))
	defer cancel()
	_, err := calls.Call(ctx, operation, input, &found)
	if err == nil {
		return found, ""
	}
	received, answered := client.Received(err)
	if !answered {
		e.t.Fatalf("%s: %v", operation, err)
	}
	return found, received.Code
}

// sends hands a message over under a key.
func (e *entrance) sends(given map[string]any, key string) (numbers, string) {
	e.t.Helper()
	return e.asks("sendMessages", client.Input{Header: http.Header{repeatable: {key}}, Body: given})
}

func TestAWorkflowTellsAPersonSomething(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	given, id := told(person), string(wire.NewID())
	given["id"] = id
	for range 2 {
		if found, reason := entrance.sends(given, "one"); found != (numbers{Queued: 1}) || reason != "" {
			t.Fatalf("K07 learns %+v, %q", found, reason)
		}
	}
	response, text := entrance.open(http.MethodGet, "/api/v1/me/messages?language=de-AT&limit=5")
	var list struct {
		Messages []map[string]any `json:"messages"`
		Unseen   int              `json:"unseen"`
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil || len(list.Messages) != 1 || list.Unseen != 1 {
		t.Fatalf("status %d, %s", response.StatusCode, text)
	}
	delete(list.Messages[0], "time")
	got, err := json.Marshal(list.Messages[0], json.Deterministic(true))
	if wanted := `{"area":"default","id":"` + id + `","kind":"message","language":"de","seen":false,` +
		`"subject":"Willkommen","text":"Schön, dass Sie da sind.","workflow":"onboarding"}`; string(got) != wanted {
		t.Errorf("the person gets %s, %v", got, err)
	}
	response, text = entrance.send(http.MethodPost, "/api/v1/me/messages/seen", `{"messages":["`+id+`"]}`, proof...)
	if response.StatusCode != http.StatusNoContent {
		t.Errorf("seen: status %d, %s", response.StatusCode, text)
	}
	if _, text = entrance.open(http.MethodGet, "/api/v1/me/messages"); failureIn(t, text)["unseen"] != 0.0 {
		t.Errorf("after the person has seen it: %s", text)
	}
	about := client.Input{Path: map[string]string{"message": id}}
	for _, each := range []struct {
		operation string
		wanted    numbers
	}{{"getMessages", numbers{Delivered: 1}}, {"withdrawMessages", numbers{}}, {"getMessages", numbers{Delivered: 1}}} {
		if found, reason := entrance.asks(each.operation, about); found != each.wanted || reason != "" {
			t.Errorf("%s: K07 learns %+v, %q", each.operation, found, reason)
		}
	}
}

func TestWhatK01CannotTellPeople(t *testing.T) {
	entrance, _ := signedIn(t, nil)
	known := told(person)
	if _, reason := entrance.sends(known, "known"); reason != "" {
		t.Fatal(reason)
	}
	for name, each := range map[string]struct {
		key    string
		change map[string]any
		wanted string
	}{
		"over Teams":        {"1", map[string]any{"channel": "teams"}, "k01.unavailable.not_built"},
		"over mail":         {"2", map[string]any{"channel": "mail"}, "k01.unavailable.not_built"},
		"after its end":     {"3", map[string]any{"until": wire.At(time.Now().Add(-time.Hour))}, "k01.invalid.request"},
		"for some only":     {"4", map[string]any{"language": "fr"}, "k01.invalid.request"},
		"under a known ID":  {"5", map[string]any{"id": known["id"]}, "k01.conflict.idempotency"},
		"under a known key": {"known", nil, "k01.conflict.idempotency"},
	} {
		given := told(person)
		for member, value := range each.change {
			given[member] = value
		}
		if _, reason := entrance.sends(given, each.key); reason != each.wanted {
			t.Errorf("%s: %q", name, reason)
		}
	}
	nobody := client.Input{Path: map[string]string{"message": string(wire.NewID())}}
	for _, operation := range []string{"getMessages", "withdrawMessages"} {
		if _, reason := entrance.asks(operation, nobody); reason != "k01.invalid.not_found" {
			t.Errorf("%s about a message that nobody has sent: %q", operation, reason)
		}
	}
	response, text := entrance.open(http.MethodGet, "/api/v1/me/messages?before="+string(wire.NewID()))
	if response.StatusCode != http.StatusBadRequest || failureIn(t, text)["code"] != "k01.invalid.request" {
		t.Errorf("a page after nothing: status %d, %s", response.StatusCode, text)
	}
}
