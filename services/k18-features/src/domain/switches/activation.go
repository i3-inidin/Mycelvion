// Activation and reactivation, which nobody does by accident (K18 LLD part 2, 4.3): somebody prepares
// it and gets a warning, confirms it with a phrase typed by hand, and a second person confirms it too
// if the installation wants that.

package switches

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// freshness is the highest age of the sign-in of whoever takes a step.
	freshness = 5 * time.Minute
	// deliberation is the time from the preparation to its confirmation by the same person.
	deliberation = 10 * time.Minute
	// secondOpinion is the time that a second person has after that.
	secondOpinion = 24 * time.Hour
)

// Administrator is a person who takes a step.
type Administrator struct {
	Person wire.Pseudonym
	// SignedIn is when they have signed in at the IDM.
	SignedIn time.Time
}

// fresh reports whether the person has signed in just before.
func (a Administrator) fresh() bool { return time.Since(a.SignedIn) <= freshness }

// Prepare starts an activation. It returns the warning that the person has to read and the phrase that
// they have to type.
func (a *Administration) Prepare(
	ctx context.Context, feature Feature, areas []wire.Area, by Administrator,
) (*Challenge, error) {
	prepared := &Challenge{
		ID: wire.NewID(), Feature: feature.ID, Areas: areas, PreparedBy: by.Person, SecondPerson: a.secondPerson,
		Phrase: fmt.Sprintf("activate %s in %d areas", feature.ID, len(areas)),
	}
	if !by.fresh() {
		refused, err := a.refuse(ctx, prepared, oldSignIn)
		if err != nil {
			return nil, err
		}
		return nil, refused
	}
	err := a.board.change(ctx, func(now *session) error {
		found, err := now.book.Records(ctx, []string{feature.ID}, areas)
		if err != nil {
			return err
		}
		if prepared.LastDeactivation, err = a.open(ctx, latest(into(Off, found))); err != nil {
			return err
		}
		prepared.Warning = warning(feature, areas, prepared.LastDeactivation)
		if prepared.KeptWarning, err = a.texts.Seal(ctx, prepared.Warning); err != nil {
			return err
		}
		prepared.WarningHash = prepared.KeptWarning.Hash
		if _, err := a.board.chain.Write(ctx, a.entry(Prepared, prepared)); err != nil {
			return err
		}
		prepared.Progress, prepared.Expires = Open, wire.At(time.Now().Add(deliberation))
		return now.book.KeepChallenge(ctx, prepared)
	})
	if err != nil {
		return nil, err
	}
	return prepared, nil
}

// Confirmation is what a person sends to confirm an activation.
type Confirmation struct {
	By          Administrator
	Feature     string
	Challenge   wire.ID
	WarningHash wire.Hash
	// Phrase, Reason and Jurisdictions come only from the person who has prepared it.
	Phrase        string
	Reason        string
	Jurisdictions []string
}

// Result is what a confirmation has led to (ActivationResult of the contract).
type Result struct {
	Progress Progress `json:"challenge"`
	// State is the state in every area; it is empty while the activation waits for a second person.
	State []Record `json:"state"`
	// Expires is until when the second person can confirm.
	Expires wire.Timestamp `json:"expires,omitzero"`
}

// Confirm is the step of the person who has prepared an activation. Afterwards the feature is on,
// unless a second person has to confirm it as well.
func (a *Administration) Confirm(ctx context.Context, given Confirmation) (*Result, error) {
	reason, err := a.texts.Seal(ctx, given.Reason)
	if err != nil {
		return nil, err
	}
	return a.step(ctx, given, Open, func(now *session, challenge *Challenge) (*Result, error) {
		challenge.KeptReason, challenge.Jurisdictions = reason, given.Jurisdictions
		if !challenge.SecondPerson {
			return a.activate(ctx, now, challenge, "")
		}
		if _, err := a.board.chain.Write(ctx, a.entry(SecondPersonWaiting, challenge)); err != nil {
			return nil, err
		}
		challenge.Progress, challenge.Expires = Waiting, wire.At(time.Now().Add(secondOpinion))
		return &Result{Progress: Waiting, Expires: challenge.Expires}, nil
	})
}

// ConfirmSecond is the step of a second person, never the one who has prepared the activation.
func (a *Administration) ConfirmSecond(ctx context.Context, given Confirmation) (*Result, error) {
	return a.step(ctx, given, Waiting, func(now *session, challenge *Challenge) (*Result, error) {
		return a.activate(ctx, now, challenge, given.By.Person)
	})
}

// step carries out a step of an activation that has come so far, or refuses it. A refusal is proven
// and counted, so it is completed like any other change, although the person gets an error.
func (a *Administration) step(
	ctx context.Context, given Confirmation, from Progress,
	work func(now *session, challenge *Challenge) (*Result, error),
) (*Result, error) {
	var result *Result
	var refused *problem.Problem
	err := a.board.change(ctx, func(now *session) error {
		challenge, err := now.book.Challenge(ctx, given.Challenge)
		if err != nil {
			return err
		}
		if !challenge.isAbout(given.Feature) || challenge.Progress == Open && from == Waiting {
			return a.unknown()
		}
		if why := challenge.objection(given, from); why != "" {
			refused, err = a.refuse(ctx, challenge, why)
		} else {
			result, err = work(now, challenge)
		}
		if err != nil {
			return err
		}
		return now.book.KeepChallenge(ctx, challenge)
	})
	switch {
	case err != nil:
		return nil, err
	case refused != nil:
		return nil, refused
	}
	result.State, err = a.open(ctx, result.State)
	return result, err
}

// activate switches the feature on.
func (a *Administration) activate(
	ctx context.Context, now *session, challenge *Challenge, second wire.Pseudonym,
) (*Result, error) {
	by := Decision{Person: challenge.PreparedBy, Second: second, Reason: challenge.KeptReason}
	if err := now.prove(ctx, a.entry(Activated, challenge), by); err != nil {
		return nil, err
	}
	challenge.Progress = Confirmed
	found, err := now.book.Records(ctx, []string{challenge.Feature}, challenge.Areas)
	return &Result{Progress: Confirmed, State: latest(found)}, err
}

// refuse proves why a step does not count, and returns the error for the person. The third refusal
// ends the activation.
func (a *Administration) refuse(ctx context.Context, challenge *Challenge, why Refusal) (*problem.Problem, error) {
	entry := a.entry(Refused, challenge)
	entry.Refusal = why
	evidence, err := a.board.chain.Write(ctx, entry)
	if err != nil {
		return nil, err
	}
	challenge.count(why)
	proven := problem.WithEvidence(evidence)
	switch why {
	case oldSignIn:
		return a.problems.New("forbidden.sign_in_age", proven), nil
	case ended:
		return a.problems.New("conflict.challenge_ended", proven), nil
	}
	return a.problems.New("invalid.confirmation", proven, problem.WithDetail(string(why))), nil
}

// entry returns what the evidence chain keeps of a step.
func (a *Administration) entry(step Kind, challenge *Challenge) Entry {
	return Entry{
		Feature: challenge.Feature, Areas: challenge.Areas, Kind: step, CatalogueVersion: a.board.catalogue.Version,
		WarningHash: challenge.WarningHash, ReasonHash: challenge.KeptReason.Hash,
		Jurisdictions: challenge.Jurisdictions, SecondPerson: challenge.SecondPerson,
	}
}

// unknown is the answer about an activation that does not exist.
func (a *Administration) unknown() error {
	return a.problems.New("invalid.not_found", problem.WithDetail("challenge"))
}
