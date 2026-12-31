// Who the rules see: the principals K02 was asked about (K03 LLD 4).

package decision

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// learn asks for the facts about principals and keeps them for the rest of the question.
func (t *trial) learn(ctx context.Context, source Facts, ids ...wire.Pseudonym) error {
	if len(ids) == 0 {
		return nil
	}
	answer, err := source.About(ctx, ids...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		found := answer.Principals[id]
		t.people[id] = found
		if found != nil {
			t.show(entityOf(found, t.call.Token.Area))
		}
	}
	t.askedAt(answer.Asked)
	return nil
}

// askedAt notes when some facts were asked for. How long an answer may be used counts from the oldest.
func (t *trial) askedAt(asked time.Time) {
	if t.asked.IsZero() || asked.Before(t.asked) {
		t.asked = asked
	}
}

// show lets the rules see an entity.
func (t *trial) show(entity cedar.Entity) {
	t.entities[entity.UID] = entity
}

// news returns the people nobody has asked K02 about yet.
func (t *trial) news(missing []string) []wire.Pseudonym {
	var found []wire.Pseudonym
	for _, name := range missing {
		// A rule can name somebody who cannot exist; there is nothing to learn about them.
		id, err := wire.ParsePseudonym(name)
		if err != nil {
			continue
		}
		if _, asked := t.people[id]; !asked && !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	return found
}

// kindOf returns the type of a principal in the entity model.
func kindOf(subject wire.Pseudonym) string {
	switch {
	case subject.IsPerson():
		return "Person"
	case subject.IsServiceAccount():
		return "ServiceAccount"
	case subject.IsAgent():
		return "Agent"
	}
	return "Service"
}

// entityOf returns a principal as the rules see it in a question about an area. The rules know a role by
// the name of a group, so a person is a member of those whose role they have there.
func entityOf(principal *facts.Principal, area wire.Area) cedar.Entity {
	id := string(principal.ID)
	if principal.ID.IsPerson() {
		groups := slices.Clone(principal.Groups)
		for _, role := range principal.Roles {
			if role.Area == area {
				groups = append(groups, role.Name)
			}
		}
		return policy.Person{
			ID: id, State: principal.State, Areas: principal.Areas, Groups: groups,
			Manager: string(principal.Manager),
		}.Entity()
	}
	if principal.ID.IsServiceAccount() {
		account := principal.Account
		return policy.ServiceAccount{
			ID: id, State: principal.State, Areas: principal.Areas, Owner: string(account.Owner),
			Deputy: string(account.Deputy), Users: account.Users, External: account.External,
		}.Entity()
	}
	return policy.Service{ID: id, Component: strings.TrimPrefix(id, "s-"), Areas: principal.Areas}.Entity()
}
