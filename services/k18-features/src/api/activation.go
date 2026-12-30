// The operations with which people switch a feature on (K18 LLD part 2, 4.3).

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// prepare is the first step.
func (a *administration) prepare(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Areas []wire.Area `json:"areas"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	feature, by, err := a.about(request)
	if err != nil {
		return nil, err
	}
	if err := a.require(ctx, feature, body.Areas, false); err != nil {
		return nil, err
	}
	prepared, err := a.switches.Prepare(ctx, feature, body.Areas, signedIn(request, by))
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, prepared), nil
}

// confirm is the second step, by the same person.
func (a *administration) confirm(ctx context.Context, request *server.Request) (*server.Answer, error) {
	given, err := a.confirmation(ctx, request, false)
	if err != nil {
		return nil, err
	}
	return done(a.switches.Confirm(ctx, given))
}

// confirmSecond is the third step, by another person.
func (a *administration) confirmSecond(ctx context.Context, request *server.Request) (*server.Answer, error) {
	given, err := a.confirmation(ctx, request, true)
	if err != nil {
		return nil, err
	}
	return done(a.switches.ConfirmSecond(ctx, given))
}

// confirmation returns what a person has sent, when they may switch the feature in all areas for which
// it was prepared. The contract has checked that they take the responsibility.
func (a *administration) confirmation(
	ctx context.Context, request *server.Request, second bool,
) (switches.Confirmation, error) {
	var body struct {
		// WarningHash is taken as it was sent: a malformed one is another one, and refused as such.
		WarningHash   string   `json:"warning_hash"`
		Phrase        string   `json:"phrase"`
		Reason        string   `json:"reason"`
		Jurisdictions []string `json:"jurisdictions"`
	}
	if err := request.Decode(&body); err != nil {
		return switches.Confirmation{}, err
	}
	feature, by, err := a.about(request)
	if err != nil {
		return switches.Confirmation{}, err
	}
	id := wire.ID(request.Path["challenge"])
	areas, err := a.switches.AreasOf(ctx, feature.ID, id)
	if err != nil {
		return switches.Confirmation{}, err
	}
	return switches.Confirmation{
		By: signedIn(request, by), Feature: feature.ID, Challenge: id, WarningHash: wire.Hash(body.WarningHash),
		Phrase: body.Phrase, Reason: body.Reason, Jurisdictions: body.Jurisdictions,
	}, a.require(ctx, feature, areas, second)
}

// signedIn returns the person with the time of their sign-in at the IDM.
func signedIn(request *server.Request, by wire.Pseudonym) switches.Administrator {
	return switches.Administrator{Person: by, SignedIn: time.Unix(request.Call.Token.AuthTime, 0)}
}

// done answers with the result of a confirmation.
func done(result *switches.Result, err error) (*server.Answer, error) {
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, result), nil
}
