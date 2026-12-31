// What people see of the secrets and do with them (K18 LLD part 3, 4). Whether they may is asked before.

package secrets

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// freshness is the highest age of the sign-in of whoever changes something.
const freshness = 5 * time.Minute

// Administrator is a person who changes something.
type Administrator struct {
	Person wire.Pseudonym
	// SignedIn is when they have signed in at the IDM.
	SignedIn time.Time
}

// Administration shows people the secrets and carries out what they have decided.
type Administration struct {
	records  Records
	seals    Seals
	chain    Chain
	problems *problem.Catalogue
}

// NewAdministration returns the administration of some secrets.
func NewAdministration(records Records, seals Seals, chain Chain, problems *problem.Catalogue) *Administration {
	return &Administration{records, seals, chain, problems}
}

// List returns the secrets of an owner, or all of them without one. The reasons are not there.
func (a *Administration) List(ctx context.Context, owner string) ([]Meta, error) {
	return a.records.All(ctx, owner)
}

// Get returns a secret with its versions and their reasons.
func (a *Administration) Get(ctx context.Context, secret Secret) (*Meta, error) {
	versions, err := a.records.Versions(ctx, secret)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, a.problems.New("invalid.not_found")
	}
	if err := a.explain(ctx, versions); err != nil {
		return nil, err
	}
	described := Describe(secret, versions)
	return &described, nil
}

// Put makes a new value the current one. The one before stays readable for the overlap, so that its
// holder has time to change over.
func (a *Administration) Put(
	ctx context.Context, secret Secret, wanted NewVersion, by Administrator,
) (*Meta, error) {
	return a.alter(ctx, secret, by, wanted.Reason, func(now *alteration) error { return now.add(ctx, wanted) })
}

// Destroy takes the value from the versions with the given numbers, or from all of them without any.
func (a *Administration) Destroy(
	ctx context.Context, secret Secret, numbers []int, reason string, by Administrator,
) (*Meta, error) {
	return a.alter(ctx, secret, by, reason, func(now *alteration) error { return now.destroy(ctx, numbers) })
}

// Refuse writes down why a request of a person does not count, and returns the refusal.
func (a *Administration) Refuse(ctx context.Context, secret Secret, refusal Refusal) error {
	return refuse(ctx, a.chain, a.problems, Entry{Secret: secret, Refusal: refusal})
}

// alter lets a person who has just signed in change a secret. What the answer needs is read before
// anything changes, so an error means that everything is as before.
func (a *Administration) alter(
	ctx context.Context, secret Secret, by Administrator, reason string, work func(now *alteration) error,
) (*Meta, error) {
	if time.Since(by.SignedIn) > freshness {
		return nil, a.Refuse(ctx, secret, OldSignIn)
	}
	why, err := a.seals.SealText(ctx, reason)
	if err != nil {
		return nil, err
	}
	now := &alteration{Administration: a, secret: secret, by: by.Person, reason: reason, why: why}
	err = a.records.Change(ctx, secret, func(book Book) error {
		versions, err := book.Versions(ctx)
		if err != nil {
			return err
		}
		if err := a.explain(ctx, versions); err != nil {
			return err
		}
		now.book, now.versions = book, versions
		return work(now)
	})
	if err != nil {
		return nil, err
	}
	described := Describe(secret, now.versions)
	return &described, nil
}

// explain fills in the reasons that people have written.
func (a *Administration) explain(ctx context.Context, versions []Version) error {
	for index := range versions {
		version := &versions[index]
		var err error
		if version.Reason, err = a.seals.OpenText(ctx, version.Why); err != nil {
			return err
		}
		if version.DestructionReason, err = a.seals.OpenText(ctx, version.WhyDestroyed); err != nil {
			return err
		}
	}
	return nil
}
