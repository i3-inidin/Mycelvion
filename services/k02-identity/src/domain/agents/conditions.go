// What has to hold for an agent before it can be kept, or can work (K02 LLD part 5, 4).

package agents

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// within makes sure that somebody wants to allow an agent no more than those of the area can have. What
// they do not touch stays as it was, also when the area has become stricter since.
func (a *Agents) within(area wire.Area, wanted Change) error {
	if wanted.MaxRuntime != nil && (*wanted.MaxRuntime <= 0 || *wanted.MaxRuntime > longest) {
		return refusal.New(refusal.InvalidAgent, "the running time is longer than nothing and at most 24 hours")
	}
	if ceiling := a.rules.Of(area).Ceiling; wanted.Ceiling.Above(ceiling) {
		return refusal.New(refusal.InvalidAgent, "the area lets its agents go only as far as "+string(ceiling))
	}
	for _, scope := range wanted.Scopes {
		_, resource, _ := strings.Cut(scope, ":")
		known, err := a.access.Scope(resource)
		if err != nil {
			return err
		}
		if !known {
			return refusal.New(refusal.InvalidAgent, fmt.Sprintf("the scope %.120q follows no pattern of k03", scope))
		}
	}
	return nil
}

// present makes sure that the people who answer for an agent are active in its area.
func (a *Agents) present(ctx context.Context, book Book, terms Terms) error {
	for _, each := range []struct {
		role   string
		person wire.Pseudonym
	}{{"owner", terms.Owner}, {"responsible person", terms.Responsible}} {
		active, err := book.Active(ctx, each.person, terms.Area)
		if err != nil {
			return err
		}
		if !active {
			return refusal.New(refusal.InvalidAgent, "the "+each.role+" is not active in the area")
		}
	}
	return nil
}

// ready makes sure that an agent may work: somebody answers for it, nobody has missed to review it, and the
// registry admits it as it is.
func (a *Agents) ready(ctx context.Context, book Book, agent Definition, now time.Time) error {
	if err := a.present(ctx, book, agent.Terms); err != nil {
		return err
	}
	if agent.overdue(now) {
		return refusal.New(refusal.WrongState, "somebody has to review the agent first")
	}
	if agent.Entry == "" {
		return refusal.New(refusal.WrongState, "the agent has no entry in the registry")
	}
	admission, err := a.admissions.Of(ctx, agent.Entry, agent.Area)
	switch {
	case err != nil:
		return err
	case !admission.Admitted:
		return refusal.New(refusal.WrongState, "the registry does not admit the agent in its area")
	case admission.Organisational != (agent.Account != ""):
		return refusal.New(refusal.WrongState, "an organisational agent, and only such a one, needs a service account")
	case agent.Ceiling.Above(admission.Ceiling):
		return refusal.New(refusal.InvalidAgent, "the registry does not admit the agent with this autonomy")
	case admission.MaxRuntime != 0 && agent.MaxRuntime > admission.MaxRuntime:
		return refusal.New(refusal.InvalidAgent, "the registry does not admit the agent for this running time")
	}
	return nil
}
