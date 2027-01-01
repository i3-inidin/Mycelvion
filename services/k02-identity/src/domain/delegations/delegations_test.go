package delegations_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

func TestWhatAPersonCanLetAnAgentDo(t *testing.T) {
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		wanted   func(*delegations.Terms)
		agent    func(*agents.Definition)
		signedIn time.Duration
		expected string
	}{
		"as the agent and its area allow": {by: person},
		"all knowledge": {by: person,
			wanted: func(wanted *delegations.Terms) { wanted.Scopes = []string{"read:knowledge"} }},
		"write where the agent reads": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Scopes = []string{"write:space/contracts"} }},
		"all targets instead of one": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Scopes = []string{"write:target/mail2"} }},
		"one scope of two": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Scopes = append(wanted.Scopes, "read:model") }},
		"further than the area": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Autonomy = agents.Unattended }},
		"further than the agent": {by: person, expected: "invalid.delegation",
			agent: func(agent *agents.Definition) { agent.Ceiling = agents.Assist }},
		"longer than the area allows": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Expires = wire.At(time.Now().Add(61 * day)) }},
		"over already": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.Expires = wire.At(time.Now().Add(-time.Minute)) }},
		"over before it begins": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.From = wanted.Expires }},
		"from yesterday on": {by: person, expected: "invalid.delegation",
			wanted: func(wanted *delegations.Terms) { wanted.From = wire.At(time.Now().Add(-day)) }},
		"by a clock that is a little behind": {by: person,
			wanted: func(wanted *delegations.Terms) { wanted.From = wire.At(time.Now().Add(-20 * time.Second)) }},
		"signed in too long ago": {by: person, signedIn: 6 * time.Minute, expected: "forbidden.sign_in_too_old"},
		"somebody who has left":  {by: gone, expected: "forbidden.denied"},
		"an agent nobody knows": {by: person, expected: "invalid.not_found",
			wanted: func(wanted *delegations.Terms) { wanted.Agent = "a-01h2xcejqtf2nbrexx3vqjhp47" }},
		"an agent of another area": {by: person, expected: "invalid.not_found",
			agent: func(agent *agents.Definition) { agent.Area = "trade" }},
		"an agent that is stopped": {by: person, expected: "invalid.not_found",
			agent: func(agent *agents.Definition) { agent.State = agents.Suspended }},
		"their own agent that is stopped": {by: owner, expected: "conflict.state",
			agent: func(agent *agents.Definition) { agent.State = agents.Suspended }},
		"an agent with an account": {by: person, expected: "unavailable.not_built",
			agent: func(agent *agents.Definition) { agent.Account = "sa-01h2xcejqtf2nbrexx3vqjhp48" }},
	} {
		bench, wanted := newBench(), terms()
		if test.wanted != nil {
			test.wanted(&wanted)
		}
		if test.agent != nil {
			test.agent(&bench.agent)
		}
		made, err := bench.Create(t.Context(), bench, as(test.by), time.Now().Add(-test.signedIn), wanted)
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && len(bench.kept) != 0 {
			t.Errorf("%s: kept %v", name, bench.kept)
		}
		if err == nil && (made.State != delegations.Active || made.Reason.Text != "" || made.Evidence.Sequence == 0 ||
			bench.kept[made.ID].Reason.Text == "" || made.SignIn.Assertion != bench.proof.Assertion) {
			t.Errorf("%s: made %+v", name, made)
		}
		if bench.asked != 0 {
			t.Errorf("%s: K03 is asked, but nobody but the person decides", name)
		}
	}
}

func TestOnlyAStandingDelegationIsReviewed(t *testing.T) {
	for name, test := range map[string]struct {
		mode     delegations.Mode
		issuer   string
		class    delegations.Class
		expected time.Duration
	}{
		"while the person works": {delegations.Interactive, telling, delegations.Telling, 0},
		"for one request":        {delegations.Once, telling, delegations.Telling, 0},
		"without the person":     {delegations.Standing, telling, delegations.Telling, 30 * day},
		"at an IDM that does not say who has left": {
			delegations.Standing, "https://other.example.org", delegations.Silent, 7 * day,
		},
	} {
		bench, wanted := newBench(), terms()
		wanted.Mode, bench.proof.Issuer = test.mode, test.issuer
		made, err := bench.Create(t.Context(), bench, as(person), time.Now(), wanted)
		if err != nil || made.IDM != test.class {
			t.Errorf("%s: %+v, %v", name, made, err)
		}
		if made.ReviewDue.IsZero() != (test.expected == 0) {
			t.Errorf("%s: review at %s", name, made.ReviewDue)
		}
		if left := time.Until(made.ReviewDue.Time); test.expected != 0 &&
			(left > test.expected || left < test.expected-time.Minute) {
			t.Errorf("%s: review in %s", name, left)
		}
	}
}

func TestTheStateFollowsTheClock(t *testing.T) {
	now := time.Now()
	later, before := wire.At(now.Add(time.Hour)), wire.At(now.Add(-time.Hour))
	for expected, change := range map[delegations.State]func(*delegations.Delegation){
		delegations.Active:        func(*delegations.Delegation) {},
		delegations.Pending:       func(about *delegations.Delegation) { about.From = later },
		delegations.ReviewOverdue: func(about *delegations.Delegation) { about.ReviewDue = before },
		delegations.Expired: func(about *delegations.Delegation) {
			about.Expires, about.ReviewDue = before, before
		},
		delegations.Revoked: func(about *delegations.Delegation) {
			about.Expires, about.RevokedReason = before, delegations.ByAdmin
		},
	} {
		about := delegations.Delegation{Terms: terms(), ReviewDue: later}
		change(&about)
		if state := about.StateAt(now); state != expected {
			t.Errorf("%s instead of %s", state, expected)
		}
	}
}

func TestWhoSeesADelegation(t *testing.T) {
	for name, test := range map[string]struct {
		by       agents.Person
		entitled agents.Action
		silent   bool
		expected string
		words    bool
	}{
		"whoever has given it":    {by: as(person), words: true},
		"the owner of the agent":  {by: as(owner)},
		"who oversees the agent":  {by: as(overseer)},
		"somebody else":           {by: as(other), expected: "invalid.not_found"},
		"somebody who reads":      {by: as(other), entitled: agents.Read},
		"nobody without K03":      {by: as(other), silent: true, expected: "no answer"},
		"nobody in another area":  {by: agents.Person{ID: person, Area: "trade"}, expected: "invalid.not_found"},
		"the person needs no K03": {by: as(person), silent: true, words: true},
	} {
		bench := newBench()
		bench.entitled, bench.silent = []agents.Action{test.entitled}, test.silent
		found, err := bench.Delegation(t.Context(), &test.by, bench.keep())
		if said(err) != test.expected || err == nil && (found.Reason.Text != "") != test.words {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
	bench := newBench()
	if found, err := bench.Delegation(t.Context(), nil, bench.keep()); err != nil || found.Reason.Text != "" {
		t.Errorf("a component: %+v, %v", found, err)
	}
	if _, err := bench.Delegation(t.Context(), nil, wire.NewID()); said(err) != "invalid.not_found" {
		t.Errorf("one that does not exist: %v", err)
	}
}

func TestTheListShowsWhatConcernsAPerson(t *testing.T) {
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		entitled agents.Action
		silent   bool
		expected int
		failure  string
	}{
		"their own":       {by: person, expected: 1},
		"of their agent":  {by: owner, expected: 2},
		"nothing":         {by: other},
		"all of the area": {by: person, entitled: agents.Read, expected: 2},
		"without K03":     {by: person, silent: true, failure: "no answer"},
	} {
		bench := newBench()
		bench.entitled, bench.silent = []agents.Action{test.entitled}, test.silent
		bench.keep()
		bench.keep(func(about *delegations.Delegation) { about.Delegator = overseer })
		found, err := bench.List(t.Context(), as(test.by), delegations.Filter{})
		if said(err) != test.failure || len(found) != test.expected {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
}

func TestWhoEndsADelegation(t *testing.T) {
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		role     delegations.End
		entitled agents.Action
		expected string
	}{
		"whoever has given it":   {by: person, role: delegations.ByDelegator},
		"the owner of the agent": {by: owner, role: delegations.ByResponsible},
		"who oversees the agent": {by: overseer, role: delegations.ByResponsible},
		"an administrator":       {by: other, role: delegations.ByAdmin, entitled: agents.Manage},
		"the owner as if it was theirs": {
			by: owner, role: delegations.ByDelegator, expected: "forbidden.denied",
		},
		"the person as if it was their agent": {
			by: person, role: delegations.ByResponsible, expected: "forbidden.denied",
		},
		"the person as administrator": {
			by: person, role: delegations.ByAdmin, expected: "denied",
		},
		"somebody else as administrator": {
			by: other, role: delegations.ByAdmin, expected: "invalid.not_found",
		},
		"somebody else as if it was theirs": {
			by: other, role: delegations.ByDelegator, expected: "invalid.not_found",
		},
		"somebody who reads, as administrator": {
			by: other, role: delegations.ByAdmin, entitled: agents.Read, expected: "denied",
		},
	} {
		bench := newBench()
		bench.entitled = []agents.Action{test.entitled}
		err := bench.Delegations.Revoke(t.Context(), bench, as(test.by), bench.keep(), test.role)
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil != slices.Equal(bench.ended, []delegations.End{test.role}) {
			t.Errorf("%s: ended %v", name, bench.ended)
		}
	}
	bench := newBench()
	over := bench.keep(func(about *delegations.Delegation) { about.Expires = wire.At(time.Now()) })
	err := bench.Delegations.Revoke(t.Context(), bench, as(person), over, delegations.ByDelegator)
	if err != nil || len(bench.ended) != 0 {
		t.Errorf("one that has ended already: %v, %v", bench.ended, err)
	}
}

// K14 can halt the key with which the words are sealed. What takes something away from an agent does not wait for it.
func TestADelegationEndsWhileItsWordsCannotBeRead(t *testing.T) {
	bench := newBench()
	bench.locked = true
	id, by := bench.keep(), as(person)
	if found, err := bench.Delegation(t.Context(), &by, id); !errors.Is(err, errLocked) {
		t.Errorf("read as %+v, %v", found, err)
	}
	err := bench.Delegations.Revoke(t.Context(), bench, by, id, delegations.ByDelegator)
	if err != nil || len(bench.ended) != 1 {
		t.Errorf("ended %v, %v", bench.ended, err)
	}
}
