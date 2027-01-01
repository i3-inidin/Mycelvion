// How delegations come into being and end.

package delegations

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

const (
	// fresh is how long ago somebody may have signed in at the IDM who delegates.
	fresh = 5 * time.Minute
	// silentReview is the longest time between two reviews when the IDM does not say who has left.
	silentReview = 7 * 24 * time.Hour
	// tolerance is how far the clock of whoever asks may be behind (K02 LLD 8).
	tolerance = 30 * time.Second
	// nobody reads the words of a delegation that is to end, so it ends also while K18 does not answer.
	nobody wire.Pseudonym = ""
)

// Create lets an agent act for the person who asks for it and who has signed in at the time given. Nobody
// else has to agree. The answer is without the words of the reason, because it is kept for a repeat of the
// request.
func (d *Delegations) Create(
	ctx context.Context, book Book, by agents.Person, signedIn time.Time, wanted Terms,
) (Delegation, error) {
	agent, err := receiver(ctx, book, by, wanted.Agent)
	if err != nil {
		return Delegation{}, err
	}
	proof, err := present(ctx, book, by, signedIn)
	if err != nil {
		return Delegation{}, err
	}
	rules, now := d.rules.Of(by.Area), time.Now()
	if err := within(wanted, *agent, rules, now); err != nil {
		return Delegation{}, err
	}
	made := Delegation{
		ID: wire.NewID(), Delegator: by.ID, Area: by.Area, Terms: wanted, SignIn: proof.SignIn, IDM: Silent,
	}
	if d.telling[proof.Issuer] {
		made.IDM = Telling
	}
	if wanted.Mode == Standing {
		made.ReviewDue = wire.At(now.Add(interval(rules, made.IDM)))
	}
	made.State = made.StateAt(now)
	kept, err := book.Delegate(ctx, made)
	kept.Reason.Text = ""
	return kept, err
}

// receiver returns the agent that somebody wants to let act for them. One that is not at work exists only for
// those who answer for it.
func receiver(ctx context.Context, book Book, by agents.Person, id wire.Pseudonym) (*agents.Definition, error) {
	agent, err := book.Receiver(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case agent == nil || agent.Area != by.Area:
		return nil, refusal.Unknown()
	case agent.State != agents.Active && !agent.AnsweredBy(by.ID):
		return nil, refusal.Unknown()
	case agent.State != agents.Active:
		return nil, refusal.New(refusal.WrongState, "the agent is not at work")
	case agent.Account != "":
		return nil, refusal.New(refusal.NotBuilt, "delegations of service accounts do not exist yet")
	}
	return agent, nil
}

// present returns the fresh sign-in of a person who is active in their area, and stays so until the change has
// ended.
func present(ctx context.Context, book Book, by agents.Person, signedIn time.Time) (*Proof, error) {
	active, err := book.Active(ctx, by.ID, by.Area)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, refusal.New(refusal.Denied, "the person is not active in the area")
	}
	proof, err := book.SignedIn(ctx, by.ID, signedIn, fresh)
	if err == nil && proof == nil {
		err = refusal.New(refusal.SignInTooOld, "a delegation needs a sign-in within the last 5 minutes")
	}
	return proof, err
}

// within makes sure that a person lets an agent do no more than the agent and its area allow.
func within(wanted Terms, agent agents.Definition, rules agents.Rules, now time.Time) error {
	for _, scope := range wanted.Scopes {
		if !covers(agent.Scopes, scope) {
			return beyond("the agent is not allowed the scope %.120q", scope)
		}
	}
	if ceiling := agents.Lowest(agent.Ceiling, rules.Ceiling); wanted.Autonomy.Above(ceiling) {
		return beyond("the agent goes only as far as %s", ceiling)
	}
	if begins := wanted.From.Time; !begins.IsZero() && begins.Before(now.Add(-tolerance)) {
		return beyond("it begins in the past")
	}
	ends := wanted.Expires.Time
	if !ends.After(now) || !ends.After(wanted.From.Time) {
		return beyond("it ends before it begins")
	}
	if ends.After(now.Add(rules.Delegation)) {
		return beyond("it lasts at most %d days in this area", int(rules.Delegation.Hours()/24))
	}
	return nil
}

// beyond returns the refusal of a delegation that goes too far.
func beyond(format string, values ...any) error {
	return refusal.New(refusal.InvalidDelegation, fmt.Sprintf(format, values...))
}

// interval returns after what time a person has to confirm a standing delegation.
func interval(rules agents.Rules, idm Class) time.Duration {
	if idm == Silent {
		return min(rules.Confirmation, silentReview)
	}
	return rules.Confirmation
}

// Revoke ends a delegation for somebody who names the role in which they do it. One that has ended already is
// no error.
func (d *Delegations) Revoke(ctx context.Context, book Book, by agents.Person, id wire.ID, role End) error {
	found, err := d.revocable(ctx, by, id, role)
	if err != nil || found.Ended() {
		return err
	}
	return book.Revoke(ctx, id, role)
}

// revocable returns a delegation that somebody may end in a role. Who may not even see it does not learn from
// the refusal that it exists.
func (d *Delegations) revocable(
	ctx context.Context, by agents.Person, id wire.ID, role End,
) (*Delegation, error) {
	if role == ByAdmin {
		return d.administered(ctx, by, id)
	}
	found, err := d.visible(ctx, by, id, nobody)
	if err != nil {
		return nil, err
	}
	is := by.ID == found.Delegator
	if role == ByResponsible {
		if is, err = d.answers(ctx, by, found.Agent); err != nil {
			return nil, err
		}
	}
	if !is {
		return nil, refusal.New(refusal.Denied, "the caller does not have the role "+string(role))
	}
	return found, nil
}

// administered does the same for an administrator. Whoever is none learns that only about a delegation that they see.
func (d *Delegations) administered(ctx context.Context, by agents.Person, id wire.ID) (*Delegation, error) {
	denied := d.access.Require(ctx, agents.Manage, by.Area)
	switch {
	case denied == nil:
		return d.inArea(ctx, by, id, nobody)
	case !refusal.IsDenial(denied):
		return nil, denied
	}
	if _, unseen := d.visible(ctx, by, id, nobody); unseen != nil {
		return nil, unseen
	}
	return nil, denied
}
