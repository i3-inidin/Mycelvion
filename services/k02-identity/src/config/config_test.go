// Tests of the configuration of an installation (contract k02.configuration.v1).

package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
)

const valid = `{
  "areas": ["trade", "works"],
  "connections": [
    {"id": "staff", "issuer": "https://idm.example.org", "areas": [{"group": "g-1", "area": "works"}],
     "sign_in": {"client_id": "mycelvion", "trust_anchor": "-----BEGIN CERTIFICATE-----", "subject_claim": "oid",
       "allowed_groups": ["g-1"]}},
    {"id": "partners", "issuer": "https://partners.example.org"}
  ],
  "clients": [
    {"name": "k01-web", "redirects": ["https://k01.example.org/signed-in"], "scopes": ["read:knowledge"]}
  ],
  "sessions": {"idle_minutes": 10},
  "services": [
    {"name": "k09-sharepoint", "scopes": ["read:knowledge"], "areas": ["works"]},
    {"name": "k12", "scopes": ["read:knowledge"]}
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
	if _, err := config.Parse([]byte(`{"areas": ["default"], "connections": []}`)); err != nil {
		t.Errorf("without a connection: %v", err)
	}
}

func TestTheConfigurationSaysOverWhomPeopleSignIn(t *testing.T) {
	read, err := config.Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if allowed := read.AllowedGroups(); len(allowed) != 1 || len(allowed["https://idm.example.org"]) != 1 {
		t.Errorf("allowed groups %v", allowed)
	}
	clients, err := read.SignInClients()
	if err != nil || clients["s-k01-web"].Name != "k01-web" || len(clients["s-k01-web"].Redirects) != 1 {
		t.Errorf("clients %+v, %v", clients, err)
	}
	if limits := read.SessionLimits(); limits.Idle != 10*time.Minute || limits.Life != 8*time.Hour {
		t.Errorf("sessions live %+v", limits)
	}
}

func TestAFaultyConfigurationIsRefused(t *testing.T) {
	for name, change := range map[string][2]string{
		"unknown field":      {`"id": "staff"`, `"id": "staff", "colour": "blue"`},
		"unknown area":       {`"area": "works"`, `"area": "nowhere"`},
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
