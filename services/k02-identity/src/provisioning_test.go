// Tests of an IDM that pushes its people to the unit k02-directory, over the network and without a
// certificate (K02 LLD 6.1). In which forms IDMs talk is tested in src/api/scim.

package main

import (
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
)

const (
	users   = "/scim/v2/Users"
	adaText = `{"externalId": "7f1c", "userName": "ada@example.org", "displayName": "Ada Example", "active": true}`
)

// pusher is an IDM that pushes its people, and at which one of them has signed in.
type pusher struct {
	*door

	second *trusttest.Unit
	place  string
	token  string
	way    http.RoundTripper
}

// openPusher runs both units of K02 that a push needs to have its effect.
func openPusher(t *testing.T) *pusher {
	t.Helper()
	return openPusherWith(t, nil)
}

// openPusherWith does the same, with more about the connection to the IDM.
func openPusherWith(t *testing.T, more func(there *idmtest.IDM) map[string]any) *pusher {
	t.Helper()
	made, end := &pusher{token: rand.Text() + rand.Text()}, time.Now().UTC().AddDate(0, 0, 2)
	made.door = openDoorWith(t, func(there *idmtest.IDM) map[string]any {
		chosen := map[string]any{"scim": map[string]any{
			"groups": false, "tokens": []any{map[string]any{
				"hash": wire.SHA256([]byte(made.token)), "valid_until": end.Format(time.DateOnly),
			}},
		}}
		if more != nil {
			maps.Copy(chosen, more(there))
		}
		return chosen
	})
	made.second = made.another(directoryUnit)
	made.place, made.way = made.second.Address(), made.stranger("k02-directory")
	return made
}

// send sends a request of the IDM and returns the answer.
func (p *pusher) send(method, path, body string) (int, map[string]any) {
	p.t.Helper()
	request, err := http.NewRequestWithContext(p.t.Context(), method, p.place+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+p.token)
	if body != "" {
		request.Header.Set("Content-Type", "application/scim+json")
	}
	response, err := p.way.RoundTrip(request)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var answer map[string]any
	if response.StatusCode != http.StatusNoContent {
		if err := json.UnmarshalRead(response.Body, &answer); err != nil {
			p.t.Fatal(err)
		}
	}
	return response.StatusCode, answer
}

// bring creates a person and returns their pseudonym.
func (p *pusher) bring(body string) wire.Pseudonym {
	p.t.Helper()
	status, made := p.send(http.MethodPost, users, body)
	if status != http.StatusCreated {
		p.t.Fatalf("answer %d %v", status, made)
	}
	return wire.Pseudonym(fmt.Sprint(made["id"]))
}

// change sends one operation for a person and returns the status.
func (p *pusher) change(person wire.Pseudonym, operation string) int {
	p.t.Helper()
	status, _ := p.send(http.MethodPatch, users+"/"+string(person), `{"Operations": [`+operation+`]}`)
	return status
}

// inside opens a second way to the database of K02.
func (s *stage) inside() *store.Store {
	s.t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		s.t.Fatal(err)
	}
	database, err := storetest.OpenWith(s.t, s.Installation, s.database, steps, privacy.Tables())
	if err != nil {
		s.t.Fatal(err)
	}
	return database
}

func TestWhoIsPushedMayUseThePlatform(t *testing.T) {
	pusher := openPusher(t)
	grace := pusher.bring(`{"externalId": "4b2a", "userName": "grace@example.org"}`)
	ada := pusher.bring(adaText)
	if status := pusher.change(ada, `{"op": "Add", "path": "manager", "value": "`+string(grace)+`"}`); status != 200 {
		t.Fatalf("manager: %d", status)
	}
	pusher.expect("k02.person.provisioned", "k02.person.provisioned", "k02.person.changed")
	for index, entry := range pusher.Chain.Entries("k02.person") {
		text := string(entry.Fields)
		if entry.Purpose != "system.provisioning" || entry.Run == "" || !strings.HasSuffix(text, `"source":"scim"}`) {
			t.Errorf("entry %d: %+v %s", index, entry, text)
		}
	}
	found, code := pusher.ask("k03", ada, nil)
	if code != "" || found.State != "active" || found.Manager != grace || len(found.Areas) != 0 {
		t.Errorf("facts %+v, %s", found, code)
	}
	// They need no allowed group, and the sign-in brings the groups that the IDM does not push.
	pusher.enter("g-works")
	if answer := pusher.signIn(pusher.browser(home), nil); answer.Get("code") == "" {
		t.Fatalf("K01 reads %v", answer)
	}
	if person := pusher.found(); person.Pseudonym != ada || fmt.Sprint(person.Areas) != "[works]" {
		t.Errorf("signed in as %+v", person)
	}
}

func TestAPushedPersonIsFoundByASealedName(t *testing.T) {
	pusher := openPusher(t)
	ada := pusher.bring(adaText)
	query := url.Values{"filter": {`userName eq "Ada@Example.org"`}}.Encode()
	status, found := pusher.send(http.MethodGet, users+"?"+query, "")
	list, _ := found["Resources"].([]any)
	if status != http.StatusOK || len(list) != 1 || !strings.Contains(fmt.Sprint(list), "displayName:Ada Example") ||
		!strings.Contains(fmt.Sprint(list), "id:"+string(ada)) {
		t.Errorf("answer %d %v", status, found)
	}
	// The other unit finds them as well: the key of the index is the same for all.
	if known, err := pusher.directory.ByUser(servicetest.Run(t), pusher.idm.Address, "ada@example.org"); err != nil ||
		len(known) != 1 || known[0].Pseudonym != ada {
		t.Errorf("the unit k02 finds %+v, %v", known, err)
	}
	var row string
	err := pusher.inside().Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT row_to_json(p)::text FROM person p").Scan(&row)
	})
	if err != nil || !strings.Contains(row, string(ada)) {
		t.Fatalf("row %q, %v", row, err)
	}
	for _, name := range []string{"ada@example.org", "Ada Example"} {
		if strings.Contains(row, name) || strings.Contains(row, fmt.Sprintf("%x", name)) {
			t.Errorf("the row contains %q", name)
		}
	}
}

func TestAPushEndsWhatAPersonHas(t *testing.T) {
	pusher, ctx := openPusher(t), servicetest.Run(t)
	ada := pusher.bring(adaText)
	_, first := pusher.session(ctx)
	if status := pusher.change(ada, `{"op": "Replace", "path": "active", "value": "False"}`); status != http.StatusOK {
		t.Fatalf("suspended: %d", status)
	}
	if _, failure := pusher.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of a suspended person: %q", failure)
	}
	if cut, err := pusher.revocations.RevokedBefore(ctx, "principal", string(ada)); err != nil || cut.IsZero() {
		t.Errorf("cut off before %s, %v", cut, err)
	}
	if status, _ := pusher.send(http.MethodDelete, users+"/"+string(ada), ""); status != http.StatusNoContent {
		t.Errorf("deleted: %d", status)
	}
	if status, answer := pusher.send(http.MethodGet, users+"/"+string(ada), ""); status != http.StatusNotFound {
		t.Errorf("afterwards: %d %v", status, answer)
	}
	if found, code := pusher.ask("k03", ada, nil); code != "" || found.State != "deprovisioned" {
		t.Errorf("facts %+v, %s", found, code)
	}
	if answer := pusher.signIn(pusher.browser(home), nil); answer.Get("error") != "access_denied" {
		t.Errorf("after leaving K01 reads %v", answer)
	}
}

func TestASuspensionTakesEffectWhileTheKeyOfTheNamesIsHalted(t *testing.T) {
	pusher, ctx := openPusher(t), servicetest.Run(t)
	ada := pusher.bring(adaText)
	_, first := pusher.session(ctx)
	pusher.Vault.HaltWrapping("k02.data")
	const suspend = `{"op": "Replace", "path": "active", "value": "False"}`
	for attempt := range 2 { // the IDM pushes again
		if status := pusher.change(ada, suspend); status != http.StatusServiceUnavailable {
			t.Errorf("attempt %d: %d", attempt, status)
		}
	}
	if _, failure := pusher.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of a suspended person: %q", failure)
	}
	if cut, err := pusher.revocations.RevokedBefore(ctx, "principal", string(ada)); err != nil || cut.IsZero() {
		t.Errorf("cut off before %s, %v", cut, err)
	}
	pusher.Vault.Release()
	if status := pusher.change(ada, suspend); status != http.StatusOK {
		t.Errorf("after the halt: %d", status)
	}
	// The first change is the sign-in, which brings the groups; the second one is the suspension.
	pusher.expect("k02.person.provisioned", "k02.person.changed", "k02.person.changed", "k02.revocation")
	if entries := pusher.Chain.Entries("k02.person"); len(entries) != 3 ||
		string(entries[2].Fields) != `{"change":"suspended","source":"scim"}` {
		t.Errorf("recorded %+v", entries)
	}
}

func TestNoChangeGoesOnWithoutItsEntryForLong(t *testing.T) {
	pusher := openPusher(t)
	pusher.Chain.Fail("halted.provider")
	ada := pusher.bring(adaText)
	if err := pusher.inside().Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE outbox SET created = created - interval '6 minutes'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const rename = `{"op": "replace", "path": "displayName", "value": "Ada L."}`
	if status := pusher.change(ada, rename); status != http.StatusServiceUnavailable {
		t.Errorf("without K13 for six minutes: %d", status)
	}
	if _, found := pusher.send(http.MethodGet, users+"/"+string(ada), ""); found["displayName"] != "Ada Example" {
		t.Errorf("a refused change has its effect: %v", found)
	}
	pusher.Chain.Fail("")
	if status := pusher.change(ada, rename); status != http.StatusOK {
		t.Errorf("with K13 again: %d", status)
	}
	pusher.expect("k02.person.provisioned", "k02.person.changed")
}

func TestOnlyAnIDMPushes(t *testing.T) {
	pusher := openPusher(t)
	if !strings.Contains(fmt.Sprint(pusher.second.Report()), "SCIM of staff") {
		t.Errorf("nobody hears that the token ends: %+v", pusher.second.Report())
	}
	pusher.token = rand.Text() + rand.Text()
	pusher.way = pusher.Identity("k12").Transport("k02-directory")
	status, answer := pusher.send(http.MethodPost, users, adaText)
	if status != http.StatusUnauthorized || answer["status"] != "401" {
		t.Errorf("a component without a token of an IDM: %d %v", status, answer)
	}
	if entries := pusher.Chain.Entries(""); len(entries) != 0 {
		t.Errorf("recorded %+v", entries)
	}
}

func TestTheProgramRunsAsOneUnit(t *testing.T) {
	for name, workload := range map[string]string{
		tokenUnit: "k02", directoryUnit: "k02-directory", reconcilerUnit: "k02-reconciler",
	} {
		if own, err := component(name); err != nil || own.Workload != workload {
			t.Errorf("%s runs as %q, %v", name, own.Workload, err)
		}
	}
	if own, err := component(""); err == nil {
		t.Errorf("without a name it runs as %q", own.Workload)
	}
}
