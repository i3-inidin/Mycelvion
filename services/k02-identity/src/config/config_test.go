// Tests of the configuration of an installation (contract k02.configuration.v1).

package config_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const valid = `{
  "areas": ["trade", "works"],
  "connections": [
    {"id": "staff", "issuer": "https://idm.example.org", "areas": [{"group": "g-1", "area": "works"}],
     "roles": [{"group": "g-7", "role": "policy-admins", "area": "works"}],
     "sign_in": {"client_id": "mycelvion", "trust_anchor": "-----BEGIN CERTIFICATE-----", "subject_claim": "oid",
       "allowed_groups": ["g-1"]},
     "listing": {"address": "https://idm.example.org/scim/v2", "subject_attribute": "externalId",
       "interval_minutes": 5}},
    {"id": "partners", "issuer": "https://partners.example.org", "scim": {"groups": true, "tokens": [
      {"hash": "sha256:0000000000000000000000000000000000000000000000000000000000000000", "valid_until": "2026-01-31"},
      {"hash": "sha256:1111111111111111111111111111111111111111111111111111111111111111", "valid_until": "2026-03-31"}
    ]}}
  ],
  "clients": [
    {"name": "k01-web", "redirects": ["https://k01.example.org/signed-in"], "scopes": ["read:knowledge"]}
  ],
  "sessions": {"idle_minutes": 10},
  "services": [
    {"name": "k09-sharepoint", "scopes": ["read:knowledge"], "areas": ["works"]},
    {"name": "k12", "scopes": ["read:knowledge"]}
  ],
  "audiences": [
    {"name": "k01-web", "for": ["k05", "k09"]},
    {"name": "k02", "for": ["k03"]},
    {"name": "k09-sharepoint", "for": ["k10"]}
  ]
}`

func TestAValidConfigurationIsRead(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Areas) != 2 || len(read.Connections) != 2 || read.Connections[0].Areas[0].Group != "g-1" {
		t.Errorf("read %+v", read)
	}
	staff, partners := read.Connections[0].SignIn, read.Connections[1].SignIn
	if staff == nil || staff.SubjectClaim != "oid" || partners != nil {
		t.Errorf("sign-in %+v and %+v", staff, partners)
	}
	services, err := read.TokenServices()
	if err != nil || len(services["s-k09-sharepoint"].Areas) != 1 || len(services["s-k12"].Areas) != 2 {
		t.Errorf("services %+v, %v", services, err)
	}
	audiences, err := read.TokenAudiences()
	if err != nil || len(audiences) != 3 || !slices.Equal(audiences["k01-web"], []string{"k05", "k09"}) {
		t.Errorf("audiences %v, %v", audiences, err)
	}
	const smallest = `{"areas": ["default"], "connections": [], "audiences": [{"name": "k02", "for": ["k03"]}]}`
	if _, err := config.Parse([]byte(smallest)); err != nil {
		t.Errorf("without a connection: %v", err)
	}
}

// Without the list no component could go on with the token of a person, and without its own entry K02 could not ask
// K03. It does not start then, and says what is missing.
func TestAConfigurationWithoutAudiencesIsRefusedByName(t *testing.T) {
	const own = `no entry of "k02" for "k03"`
	for _, each := range []struct{ listed, missing string }{
		{``, "audiences"},
		{`, "audiences": []`, "audiences"},
		{`, "audiences": [{"name": "k01", "for": ["k03"]}]`, own},
		{`, "audiences": [{"name": "k02", "for": ["k04"]}]`, own},
	} {
		_, err := config.Parse([]byte(`{"areas": ["default"], "connections": []` + each.listed + `}`))
		if err == nil || !strings.Contains(err.Error(), each.missing) {
			t.Errorf("with %q: %v", each.listed, err)
		}
	}
}

func TestTheConfigurationSaysOverWhomPeopleSignIn(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if rules := read.DirectoryRules(); len(rules) != 2 || len(rules["https://idm.example.org"].Allowed) != 1 {
		t.Errorf("rules %+v", rules)
	}
	clients, err := read.SignInClients()
	if err != nil || clients["s-k01-web"].Name != "k01-web" || len(clients["s-k01-web"].Redirects) != 1 {
		t.Errorf("clients %+v, %v", clients, err)
	}
	if limits := read.SessionLimits(); limits.Idle != 10*time.Minute || limits.Life != 8*time.Hour {
		t.Errorf("sessions live %+v", limits)
	}
}

func TestTheConfigurationSaysWhoHasARole(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	_, roles, err := read.DirectoryPlaces()
	if err != nil {
		t.Fatal(err)
	}
	found, _ := roles.Of(&directory.Person{
		Subject: directory.Subject{Issuer: "https://idm.example.org"}, Areas: read.Areas, Groups: []string{"g-7"},
	})
	if len(found) != 1 || found[0] != (directory.Role{Name: "policy-admins", Area: "works"}) {
		t.Errorf("roles %v", found)
	}
	if rule := read.DirectoryRules()["https://idm.example.org"]; !slices.Equal(rule.Entitled, []string{"g-7"}) {
		t.Errorf("groups with a role %v", rule.Entitled)
	}
}

func TestTheConfigurationSaysWhichIDMPushes(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	rules := read.DirectoryRules()
	staff, partners := rules["https://idm.example.org"], rules["https://partners.example.org"]
	if staff.Pushed || staff.GroupsPushed || !partners.Pushed || !partners.GroupsPushed {
		t.Errorf("rules %+v", rules)
	}
	if !staff.Listed || partners.Listed {
		t.Errorf("K02 reads the people of others: %+v", rules)
	}
	idms, err := read.PushingIDMs()
	if err != nil || len(idms.All()) != 1 {
		t.Fatalf("pushing IDMs %+v, %v", idms, err)
	}
	found := idms.All()[0]
	if found.ID != "partners" || found.Issuer != "https://partners.example.org" || len(found.Tokens) != 2 ||
		!found.Tokens[0].End.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("pushing IDM %+v", found)
	}
}

func TestTheConfigurationSaysWhereK02ReadsThePeople(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	staff, partners := read.Connections[0].Listing, read.Connections[1].Listing
	if staff == nil || staff.SubjectAttribute != "externalId" || staff.IntervalMinutes != 5 || partners != nil {
		t.Errorf("listings %+v and %+v", staff, partners)
	}
}

func TestAFaultyConfigurationIsRefused(t *testing.T) {
	for name, change := range map[string][2]string{
		"unknown field":      {`"id": "staff"`, `"id": "staff", "colour": "blue"`},
		"unknown area":       {`"area": "works"`, `"area": "nowhere"`},
		"unknown place":      {`"policy-admins", "area": "works"`, `"policy-admins", "area": "nowhere"`},
		"role somewhere":     {`"policy-admins", "area": "works"`, `"policy-admins"`},
		"role with a space":  {`"policy-admins"`, `"policy admins"`},
		"group leads twice":  {`{"group": "g-1"`, `{"group": "g-1", "area": "trade"}, {"group": "g-1"`},
		"same name":          {`"id": "partners"`, `"id": "staff"`},
		"same issuer":        {`https://partners.example.org`, `https://idm.example.org`},
		"issuer without TLS": {`https://partners.example.org`, `http://partners.example.org`},
		"no trust anchor":    {`"-----BEGIN CERTIFICATE-----"`, `"idm.example.org"`},
		"no name at the IDM": {`"client_id": "mycelvion", `, ``},
		"no area":            {`["trade", "works"]`, `[]`},
		"client of nobody":   {`"name": "k01-web"`, `"name": "k05"`},
		"longer session":     {`"idle_minutes": 10`, `"idle_minutes": 60`},
		"redirect over HTTP": {`https://k01.example.org/`, `http://k01.example.org/`},
		"redirect with mark": {`/signed-in"`, `/signed-in#here"`},
		"service twice":      {`"name": "k12"`, `"name": "k09-sharepoint"`},
		"service nowhere":    {`"areas": ["works"]`, `"areas": ["nowhere"]`},
		"service of nobody":  {`"name": "k12"`, `"name": "wiki"`},
		"no scope":           {`"scopes": ["read:knowledge"], "areas"`, `"scopes": [], "areas"`},
		"scope without mode": {`"scopes": ["read:knowledge"], "areas"`, `"scopes": ["knowledge"], "areas"`},
		"audiences twice":    {`{"name": "k09-sharepoint", "for"`, `{"name": "k01-web", "for"`},
		"for a unit":         {`["k05", "k09"]`, `["k05", "k09-sharepoint"]`},
		"for nobody":         {`["k05", "k09"]`, `[]`},
		"token for too long": {`"2026-01-31"`, `"2999-01-31"`},
		"token twice":        {strings.Repeat("1", 64), strings.Repeat("0", 64)},
		"token not hashed":   {`"sha256:1111`, `"1111`},
		"no such day":        {`"2026-01-31"`, `"2026-02-30"`},
		"listing of nobody":  {`"allowed_groups": ["g-1"]`, `"allowed_groups": []`},
		"listing over HTTP":  {`https://idm.example.org/scim`, `http://idm.example.org/scim`},
		"listing too often":  {`"interval_minutes": 5`, `"interval_minutes": 1`},
		"listing by name":    {`"externalId"`, `"userName"`},
		"nobody to list for": {`"issuer": "https://partners.example.org", `, `"issuer": "https://partners.example.org",
      "listing": {"address": "https://partners.example.org/scim"}, `},
		"client twice": {`"clients": [`, `"clients": [
    {"name": "k01-web", "redirects": ["https://k01.example.org/"], "scopes": ["read:knowledge"]},`},
	} {
		text := strings.Replace(valid, change[0], change[1], 1)
		if text == valid {
			t.Fatalf("%s: the test changes nothing", name)
		}
		if _, err := config.Parse([]byte(text)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
