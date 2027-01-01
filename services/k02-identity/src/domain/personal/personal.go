// Package personal has the form in which people get what K02 has about them (operation exportPerson).
package personal

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// Page is a page of what there is about a person.
type Page struct {
	// Person and Sessions are only in the first page.
	Person   *Person   `json:"person,omitzero"`
	Sessions []Session `json:"sessions,omitzero"`
	Agents   []Agent   `json:"agents"`
	// Next is where the following page starts; it is empty in the last one.
	Next wire.Pseudonym `json:"next,omitzero"`
}

// Person is the entry of the person in the directory, with the names that nobody else gets.
type Person struct {
	Pseudonym     wire.Pseudonym   `json:"pseudonym"`
	State         directory.State  `json:"state"`
	Source        directory.Source `json:"source"`
	Issuer        string           `json:"issuer"`
	Subject       string           `json:"subject"`
	Names         directory.Names  `json:"names"`
	Areas         []wire.Area      `json:"areas"`
	Groups        []string         `json:"groups"`
	Manager       wire.Pseudonym   `json:"manager,omitzero"`
	RevokedBefore wire.Timestamp   `json:"revoked_before,omitzero"`
	Created       wire.Timestamp   `json:"created"`
	Updated       wire.Timestamp   `json:"updated"`
}

// Of returns the entry of a person with their opened names.
func Of(person *directory.Person, names directory.Names) *Person {
	return &Person{
		Pseudonym: person.Pseudonym, State: person.State, Source: person.Source,
		Issuer: person.Subject.Issuer, Subject: person.Subject.ID, Names: names,
		Areas: person.Areas, Groups: person.Groups, Manager: person.Manager,
		RevokedBefore: at(person.RevokedBefore), Created: at(person.Created), Updated: at(person.Updated),
	}
}

// at returns a time as contracts write it; zero stays zero.
func at(moment time.Time) wire.Timestamp {
	if moment.IsZero() {
		return wire.Timestamp{}
	}
	return wire.At(moment)
}

// Session says where the person is signed in.
type Session struct {
	Client   wire.Pseudonym `json:"client"`
	SignedIn wire.Timestamp `json:"signed_in"`
	Used     wire.Timestamp `json:"used"`
	Ends     wire.Timestamp `json:"ends"`
}

// Agent is an agent that has to do with the person, and what they have found out about it.
type Agent struct {
	ID          wire.Pseudonym `json:"agent"`
	Name        string         `json:"name"`
	Area        wire.Area      `json:"area"`
	State       agents.State   `json:"state"`
	Owner       bool           `json:"owner"`
	Responsible bool           `json:"responsible"`
	Reviews     []Review       `json:"reviews"`
	// Delegations are what the person lets the agent do, or has let it do.
	Delegations []delegations.Delegation `json:"delegations"`
}

// Review is what the person has recorded about an agent.
type Review struct {
	Kind   agents.ReviewKind `json:"kind"`
	Result agents.Result     `json:"result"`
	Time   wire.Timestamp    `json:"time"`
}
