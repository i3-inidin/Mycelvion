// Tests of the SCIM service in the forms in which IDMs really talk, with people in memory (contract
// k02.scim.v1, RFC 7644).

package scim_test

import (
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api/scim"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory/directorytest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
)

const (
	address    = "https://k02.example.org"
	enterprise = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	own        = "urn:mycelvion:params:scim:schemas:extension:1.0:User"
	users      = "/scim/v2/Users"
)

// adaText is a new person as Entra ID sends them, with much that K02 does not keep.
const adaText = `{
  "schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "` + enterprise + `"],
  "externalId": "7f1c", "userName": "Ada@example.org", "active": true, "displayName": "Ada Example",
  "emails": [{"type": "home", "value": "ada@home.example"}, {"type": "work", "value": "ada@example.org"}],
  "name": {"formatted": "Ada Example", "givenName": "Ada", "familyName": "Example"}, "title": "Clerk",
  "addresses": [], "phoneNumbers": null, "roles": [{"value": "clerk"}],
  "` + enterprise + `": {"department": "Trade", "manager": null}
}`

// service is a running SCIM service and the people behind it.
type service struct {
	t       *testing.T
	address string
	people  *directorytest.People
	// staff and partners are the tokens of two IDMs, old is one that has ended.
	staff, partners, old string
}

// start runs a service for two IDMs.
func start(t *testing.T) *service {
	t.Helper()
	made := &service{t: t, people: directorytest.NewPeople()}
	token := func(into *string, valid time.Duration) push.Token {
		*into = rand.Text() + rand.Text()
		return push.Token{Hash: wire.SHA256([]byte(*into)), End: time.Now().Add(valid)}
	}
	idms, err := push.New([]push.Connection{
		{ID: "staff", Issuer: "https://idm.example.org", Tokens: []push.Token{
			token(&made.staff, time.Hour), token(&made.old, 0),
		}},
		{ID: "partners", Issuer: "https://partners.example.org", Tokens: []push.Token{
			token(&made.partners, time.Hour),
		}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people := directory.New(made.people, directorytest.Vault{}, areas, directory.Rules{})
	handler, err := server.New(server.Settings{
		Catalogue: api.Catalogue, Log: slog.New(slog.DiscardHandler),
		Provided: []server.Provided{scim.New(address, people, idms).Provided()},
	})
	if err != nil {
		t.Fatal(err)
	}
	running := httptest.NewServer(handler)
	t.Cleanup(running.Close)
	made.address = running.URL
	return made
}

// reply is an answer of the service.
type reply struct {
	status int
	header http.Header
	body   map[string]any
}

// text returns a member of the answer as text.
func (r reply) text(name string) string { return fmt.Sprint(r.body[name]) }

// as sends a request with a token.
func (s *service) as(token, method, path, body string) reply {
	s.t.Helper()
	request, err := http.NewRequestWithContext(s.t.Context(), method, s.address+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/scim+json; charset=utf-8")
	}
	if token != "" {
		request.Header.Set("Authorization", token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer := reply{status: response.StatusCode, header: response.Header}
	if response.StatusCode == http.StatusNoContent {
		return answer
	}
	if err := json.UnmarshalRead(response.Body, &answer.body); err != nil {
		s.t.Fatalf("%s %s answers %d: %v", method, path, answer.status, err)
	}
	return answer
}

// send sends a request of the staff's IDM.
func (s *service) send(method, path, body string) reply {
	s.t.Helper()
	return s.as("Bearer "+s.staff, method, path, body)
}

// create brings in ada and returns the path of her resource.
func (s *service) create() string {
	s.t.Helper()
	made := s.send(http.MethodPost, users, adaText)
	if made.status != http.StatusCreated {
		s.t.Fatalf("answer %+v", made)
	}
	return users + "/" + made.text("id")
}

func TestAnIDMBringsAPerson(t *testing.T) {
	running := start(t)
	made := running.send(http.MethodPost, users, adaText)
	id := made.text("id")
	if made.status != http.StatusCreated || made.header.Get("Location") != address+users+"/"+id ||
		made.header.Get("Content-Type") != "application/scim+json" {
		t.Fatalf("answer %+v", made)
	}
	for name, value := range map[string]string{
		"userName": "Ada@example.org", "displayName": "Ada Example", "active": "true", "externalId": "7f1c",
		"emails": "[map[primary:true value:ada@example.org]]",
		own:      "map[areas:[default] pseudonym:" + id + "]",
		"name":   "<nil>", "title": "<nil>", "roles": "<nil>", enterprise: "<nil>",
	} {
		if made.text(name) != value {
			t.Errorf("%s: %q", name, made.text(name))
		}
	}
	if again := running.send(http.MethodPost, users, adaText); again.status != http.StatusConflict ||
		again.text("scimType") != "uniqueness" || again.text("status") != "409" {
		t.Errorf("a second time: %+v", again)
	}
	found := running.send(http.MethodGet, users+"/"+id, "")
	if found.status != http.StatusOK || fmt.Sprint(found.body) != fmt.Sprint(made.body) {
		t.Errorf("read %+v, was %+v", found.body, made.body)
	}
	if gone := running.send(http.MethodDelete, users+"/"+id, ""); gone.status != http.StatusNoContent {
		t.Errorf("deleted: %+v", gone)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if after := running.send(method, users+"/"+id, ""); after.status != http.StatusNotFound {
			t.Errorf("%s afterwards: %+v", method, after)
		}
	}
	if back := running.send(http.MethodPost, users, adaText); back.text("id") != id {
		t.Errorf("back again: %+v", back)
	}
}

func TestAnIDMReplacesAPerson(t *testing.T) {
	running := start(t)
	place := running.create()
	changed := running.send(http.MethodPut, place, `{"USERNAME": "ada2", "active": "False"}`)
	for name, value := range map[string]string{
		"userName": "ada2", "active": "false", "externalId": "7f1c", "displayName": "<nil>", "emails": "<nil>",
	} {
		if changed.text(name) != value {
			t.Errorf("%s: %+v", name, changed)
		}
	}
	for name, body := range map[string]string{
		"no user name":     `{"externalId": "7f1c"}`,
		"another person":   `{"externalId": "7f1d", "userName": "ada"}`,
		"not an object":    `["ada"]`,
		"twice":            `{"userName": "ada", "username": "eve"}`,
		"name of no text":  `{"userName": 7}`,
		"address as text":  `{"userName": "ada", "emails": "ada@example.org"}`,
		"endless name":     `{"userName": "` + strings.Repeat("a", 1025) + `"}`,
		"unreadable place": `{"userName": "ada", "emails[": "ada@example.org"}`,
	} {
		if answer := running.send(http.MethodPut, place, body); answer.status != http.StatusBadRequest ||
			answer.text("scimType") == "<nil>" || answer.text("detail") == "" {
			t.Errorf("%s: %+v", name, answer)
		}
	}
	for _, body := range []string{`{"userName": "eve"}`, `{"externalId": null, "userName": "eve"}`} {
		if answer := running.send(http.MethodPost, users, body); answer.text("scimType") != "invalidValue" {
			t.Errorf("nobody knows who %s is: %+v", body, answer)
		}
	}
	if found := running.send(http.MethodGet, place, ""); found.text("userName") != "ada2" {
		t.Errorf("afterwards %+v", found)
	}
}

func TestAnIDMKnowsOnlyItsOwnPeople(t *testing.T) {
	running := start(t)
	place, partner := running.create(), "bearer "+running.partners
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if answer := running.as(partner, method, place, ""); answer.status != http.StatusNotFound {
			t.Errorf("%s: %+v", method, answer)
		}
	}
	if found := running.as(partner, http.MethodGet, users, ""); found.text("totalResults") != "0" {
		t.Errorf("list %+v", found)
	}
	made := running.as(partner, http.MethodPost, users, adaText)
	if made.status != http.StatusCreated || strings.HasSuffix(place, made.text("id")) {
		t.Errorf("a person of the same name elsewhere: %+v", made)
	}
}

func TestWithoutAValidTokenNothingHappens(t *testing.T) {
	running := start(t)
	for name, token := range map[string]string{
		"none": "", "of nobody": "Bearer " + rand.Text() + rand.Text(), "ended": "Bearer " + running.old,
		"of another kind": "Basic " + running.staff, "without its kind": running.staff,
	} {
		answer := running.as(token, http.MethodPost, users, adaText)
		if answer.status != http.StatusUnauthorized || answer.header.Get("WWW-Authenticate") != "Bearer" ||
			answer.text("status") != "401" || answer.text("scimType") != "<nil>" {
			t.Errorf("%s: %+v", name, answer)
		}
	}
	if len(running.people.All) != 0 {
		t.Errorf("%d people", len(running.people.All))
	}
}

func TestTheServiceSaysWhatItCanDo(t *testing.T) {
	running := start(t)
	place := running.create()
	if said := running.send(http.MethodGet, "/scim/v2/ServiceProviderConfig", ""); said.status != http.StatusOK ||
		said.text("patch") != "map[supported:true]" || said.text("etag") != "map[supported:false]" {
		t.Errorf("configuration %+v", said)
	}
	if said := running.send(http.MethodGet, "/scim/v2/ResourceTypes", ""); said.text("totalResults") != "1" {
		t.Errorf("resource types %+v", said)
	}
	schemas := running.send(http.MethodGet, "/scim/v2/Schemas", "").text("Resources")
	for name := range running.send(http.MethodGet, place, "").body {
		common := slices.Contains([]string{"schemas", "id", "externalId", "meta"}, name)
		if !common && !strings.Contains(schemas, ":"+name) {
			t.Errorf("%s is in no schema", name)
		}
	}
	if answer := running.send(http.MethodPost, "/scim/v2/Groups", `{"displayName": "Staff"}`); answer.status !=
		http.StatusNotImplemented || answer.text("code") != "k02.unavailable.not_built" {
		t.Errorf("a group: %+v", answer)
	}
}
