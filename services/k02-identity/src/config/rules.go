// What the configuration of the installation means for the rules of K02.

package config

import (
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// DirectoryPlaces returns the rules by which people belong to areas and have roles there.
func (c Configuration) DirectoryPlaces() (directory.Areas, directory.Roles, error) {
	var groups []directory.AreaOfGroup
	var entitled []directory.RoleOfGroup
	for _, connection := range c.Connections {
		for _, each := range connection.Areas {
			groups = append(groups, directory.AreaOfGroup{
				Issuer: connection.Issuer, Group: each.Group, Area: each.Area,
			})
		}
		for _, each := range connection.Roles {
			entitled = append(entitled, directory.RoleOfGroup{
				Issuer: connection.Issuer, Group: each.Group, Role: directory.Role{Name: each.Role, Area: each.Area},
			})
		}
	}
	areas, err := directory.NewAreas(c.Areas, groups)
	if err != nil {
		return directory.Areas{}, directory.Roles{}, err
	}
	roles, err := directory.NewRoles(areas, entitled)
	return areas, roles, err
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
		for _, each := range connection.Roles {
			rule.Entitled = append(rule.Entitled, each.Group)
		}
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

const (
	// itself is the unit of K02 that gives the tokens, and decider whom it asks about the rights of people.
	itself  = "k02"
	decider = "k03"
)

// TokenAudiences returns which component gets tokens for which others. Without a token for K03, K02 could only refuse
// what people want from it, as if they had no right to it.
func (c Configuration) TokenAudiences() (tokens.Audiences, error) {
	audiences := make(tokens.Audiences, len(c.Audiences))
	for _, each := range c.Audiences {
		if audiences[each.Name] != nil {
			return nil, fmt.Errorf("the audiences of %q are listed twice", each.Name)
		}
		audiences[each.Name] = each.For
	}
	if !slices.Contains(audiences[itself], decider) {
		return nil, fmt.Errorf("the audiences have no entry of %q for %q, so K02 could not ask about the rights of "+
			"people; take the whole list from the units of the release", itself, decider)
	}
	return audiences, nil
}
