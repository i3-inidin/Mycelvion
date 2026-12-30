// Package config reads what the operator decides for K02: the settings of the unit from its
// environment, and the configuration of the installation from one document (K02 LLD 7.3; contract
// k02.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

//go:embed generated/k02.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Configuration is the configuration of the installation.
type Configuration struct {
	Areas       []wire.Area  `json:"areas"`
	Connections []Connection `json:"connections"`
	Clients     []Client     `json:"clients"`
	Sessions    Sessions     `json:"sessions"`
	Services    []Service    `json:"services"`
}

// Sessions says how long people stay signed in at K01.
type Sessions struct {
	IdleMinutes int `json:"idle_minutes"`
	Hours       int `json:"hours"`
}

// Connection is a connection to an IDM of the customer.
type Connection struct {
	ID     string        `json:"id"`
	Issuer string        `json:"issuer"`
	Areas  []AreaOfGroup `json:"areas"`
	// SignIn is nil when nobody signs in over the connection.
	SignIn *SignIn `json:"sign_in"`
	// SCIM is nil when the IDM pushes nothing.
	SCIM *SCIM `json:"scim"`
	// Listing is nil when K02 does not read who is still at the IDM.
	Listing *Listing `json:"listing"`
}

// check returns why nobody could use the platform over a connection: a listing keeps only people who are in
// an allowed group or whom SCIM has brought.
func (c Connection) check() error {
	if c.Listing != nil && c.SCIM == nil && len(c.SignIn.AllowedGroups) == 0 {
		return errors.New("a listing without allowed_groups and without scim takes the platform from everybody")
	}
	return nil
}

// Listing is where K02 reads who is still at an IDM, and how often.
type Listing struct {
	Address          string   `json:"address"`
	Scopes           []string `json:"scopes"`
	SubjectAttribute string   `json:"subject_attribute"`
	IntervalMinutes  int      `json:"interval_minutes"`
}

// SCIM is how an IDM pushes its people.
type SCIM struct {
	Tokens []BearerToken `json:"tokens"`
	// Groups says that the IDM pushes its groups as well.
	Groups bool `json:"groups"`
}

// BearerToken is what the operator has of a token of the IDM.
type BearerToken struct {
	Hash wire.Hash `json:"hash"`
	// ValidUntil is the last day of the token.
	ValidUntil string `json:"valid_until"`
}

// SignIn is how K02 is a client of an IDM over OpenID Connect.
type SignIn struct {
	ClientID     string   `json:"client_id"`
	TrustAnchor  string   `json:"trust_anchor"`
	Discovery    string   `json:"discovery"`
	Scopes       []string `json:"scopes"`
	SubjectClaim string   `json:"subject_claim"`
	GroupsClaim  string   `json:"groups_claim"`
	// AllowedGroups let their members in although the IDM does not push them.
	AllowedGroups []string `json:"allowed_groups"`
}

// AreaOfGroup makes the members of a group members of an area.
type AreaOfGroup struct {
	Group string    `json:"group"`
	Area  wire.Area `json:"area"`
}

// Client is a unit of K01 over which people sign in.
type Client struct {
	Name      string   `json:"name"`
	Redirects []string `json:"redirects"`
	Scopes    []string `json:"scopes"`
}

// Service is a component that may act on its own account.
type Service struct {
	Name   string      `json:"name"`
	Scopes []string    `json:"scopes"`
	Areas  []wire.Area `json:"areas"`
}

// Read returns the configuration from the file that the settings name.
func Read(settings *config.Reader) (Configuration, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return Configuration{}, err
	}
	read, err := Parse(text)
	if err != nil {
		return Configuration{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// Parse reads a configuration and checks it against the contract and what a schema cannot say.
func Parse(text []byte) (Configuration, error) {
	if err := document.CheckDocument(text); err != nil {
		return Configuration{}, err
	}
	var read Configuration
	if err := json.Unmarshal(text, &read); err != nil {
		return Configuration{}, fmt.Errorf("read document: %w", err)
	}
	names, issuers := map[string]bool{}, map[string]bool{}
	for _, connection := range read.Connections {
		if names[connection.ID] || issuers[connection.Issuer] {
			return Configuration{}, errors.New("two connections have the same id or the same issuer")
		}
		names[connection.ID], issuers[connection.Issuer] = true, true
		if err := connection.check(); err != nil {
			return Configuration{}, fmt.Errorf("connection %q: %w", connection.ID, err)
		}
	}
	if _, err := read.DirectoryAreas(); err != nil {
		return Configuration{}, err
	}
	if _, err := read.TokenServices(); err != nil {
		return Configuration{}, err
	}
	if _, err := read.SignInClients(); err != nil {
		return Configuration{}, err
	}
	if _, err := read.PushingIDMs(); err != nil {
		return Configuration{}, err
	}
	return read, nil
}

// DirectoryAreas returns the rules by which people belong to areas.
func (c Configuration) DirectoryAreas() (directory.Areas, error) {
	var groups []directory.AreaOfGroup
	for _, connection := range c.Connections {
		for _, each := range connection.Areas {
			groups = append(groups, directory.AreaOfGroup{
				Issuer: connection.Issuer, Group: each.Group, Area: each.Area,
			})
		}
	}
	return directory.NewAreas(c.Areas, groups)
}

// DirectoryRules returns how the directory follows each IDM.
func (c Configuration) DirectoryRules() directory.Rules {
	rules := directory.Rules{}
	for _, connection := range c.Connections {
		var rule directory.Rule
		if connection.SignIn != nil {
			rule.Allowed = connection.SignIn.AllowedGroups
		}
		rule.Pushed = connection.SCIM != nil
		rule.GroupsPushed = rule.Pushed && connection.SCIM.Groups
		rule.Listed = connection.Listing != nil
		rules[connection.Issuer] = rule
	}
	return rules
}

// PushingIDMs returns the IDMs that push their people.
func (c Configuration) PushingIDMs() (*push.Connections, error) {
	var listed []push.Connection
	for _, connection := range c.Connections {
		if connection.SCIM == nil {
			continue
		}
		pushing := push.Connection{ID: connection.ID, Issuer: connection.Issuer}
		for _, token := range connection.SCIM.Tokens {
			last, err := time.Parse(time.DateOnly, token.ValidUntil)
			if err != nil {
				return nil, fmt.Errorf("connection %q: end of a token: %w", connection.ID, err)
			}
			pushing.Tokens = append(pushing.Tokens, push.Token{Hash: token.Hash, End: last.AddDate(0, 0, 1)})
		}
		listed = append(listed, pushing)
	}
	return push.New(listed, time.Now())
}

// SignInClients returns the units of K01 over which people sign in.
func (c Configuration) SignInClients() (signin.Clients, error) {
	listed := make([]signin.Client, len(c.Clients))
	for index, each := range c.Clients {
		listed[index] = signin.Client{
			Name: each.Name, Redirects: each.Redirects, Scope: tokens.NewScope(each.Scopes...),
		}
	}
	return signin.NewClients(listed...)
}

// SessionLimits returns how long sessions live: what the design allows, unless the operator has chosen
// less (K02 LLD part 4, 4).
func (c Configuration) SessionLimits() signin.Limits {
	limits := signin.Limits{Life: 8 * time.Hour, Idle: 30 * time.Minute}
	if c.Sessions.Hours != 0 {
		limits.Life = time.Duration(c.Sessions.Hours) * time.Hour
	}
	if c.Sessions.IdleMinutes != 0 {
		limits.Idle = time.Duration(c.Sessions.IdleMinutes) * time.Minute
	}
	return limits
}

// TokenServices returns the components that may act on their own account.
func (c Configuration) TokenServices() (tokens.Services, error) {
	listed := make([]tokens.Service, len(c.Services))
	for index, each := range c.Services {
		for _, area := range each.Areas {
			if !slices.Contains(c.Areas, area) {
				return nil, fmt.Errorf("service %q works in the area %q, which does not exist", each.Name, area)
			}
		}
		if len(each.Areas) == 0 {
			each.Areas = c.Areas
		}
		listed[index] = tokens.Service{Name: each.Name, Areas: each.Areas, Scope: tokens.NewScope(each.Scopes...)}
	}
	return tokens.NewServices(listed...)
}
