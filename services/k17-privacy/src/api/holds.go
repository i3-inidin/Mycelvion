// Legal holds: two people set and release them, and holders ask for them before they delete (K17 LLD
// 3.1).

package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
)

// The actions of K03 on legal holds.
const (
	readHolds   = "legal-hold.read"
	manageHolds = "legal-hold.manage"
)

// Register keeps the legal holds; postgres.Holds does.
type Register interface {
	Propose(ctx context.Context, request *server.Request, wanted holds.Hold, by wire.Pseudonym) (holds.Hold, error)
	Decide(ctx context.Context, request *server.Request, order holds.Order) (holds.Hold, error)
	Find(ctx context.Context, area wire.Area, id wire.ID) (holds.Hold, error)
	List(ctx context.Context, area wire.Area) ([]holds.Hold, error)
	// Keeping returns the holds in force that name a person.
	Keeping(ctx context.Context, person wire.Pseudonym) ([]holds.Hold, error)
}

// legalHold is a hold as the contract shows it to people.
type legalHold struct {
	ID        wire.ID          `json:"id"`
	Area      wire.Area        `json:"area"`
	State     holds.State      `json:"state"`
	Case      string           `json:"case_reference"`
	Persons   []wire.Pseudonym `json:"persons"`
	Holders   []string         `json:"holders"`
	Since     wire.Timestamp   `json:"since,omitzero"`
	ReviewDue wire.Timestamp   `json:"review_due"`
	Steps     []holdStep       `json:"steps"`
}

// holdStep is a change of a hold with its person.
type holdStep struct {
	Change        holds.Change   `json:"change"`
	By            wire.Pseudonym `json:"by"`
	At            wire.Timestamp `json:"at"`
	Justification string         `json:"justification,omitzero"`
}

// holdReference is all that a holder learns about a hold.
type holdReference struct {
	ID      wire.ID        `json:"id"`
	Holders []string       `json:"holders"`
	Since   wire.Timestamp `json:"since"`
}

// show returns a hold as the contract has it.
func show(hold holds.Hold) legalHold {
	shown := legalHold{
		ID: hold.ID, Area: hold.Area, State: hold.State, Case: hold.Case, Persons: hold.Persons,
		Holders: hold.Holders, Since: moment(hold.Since), ReviewDue: wire.At(hold.ReviewDue),
		Steps: make([]holdStep, len(hold.Steps)),
	}
	for index, each := range hold.Steps {
		shown.Steps[index] = holdStep{each.Change, each.By, wire.At(each.At), each.Justification}
	}
	return shown
}

// legalHolds answers the operations about legal holds.
type legalHolds struct {
	register Register
	rights   Rights
	people   People
}

// Holds returns the operations about legal holds.
func Holds(register Register, rights Rights, people People) server.Handlers {
	h := legalHolds{register, rights, people}
	return server.Handlers{
		"proposeLegalHold": h.propose, "decideLegalHold": h.decide, "getLegalHold": h.get,
		"listLegalHolds": h.list, "checkLegalHolds": h.check,
	}
}

// propose proposes a hold for people of the area of the caller.
func (h legalHolds) propose(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Case      string           `json:"case_reference"`
		Persons   []wire.Pseudonym `json:"persons"`
		Holders   []string         `json:"holders"`
		ReviewDue wire.Timestamp   `json:"review_due"`
	}
	if err := read(request, &body); err != nil {
		return nil, err
	}
	for _, each := range body.Holders {
		if _, found := holders.Find(each); !found {
			return nil, Catalogue.New("invalid.holder",
				problem.WithDetail(fmt.Sprintf("%s is not a holder of personal data", each)))
		}
	}
	if err := require(ctx, h.rights, request, manageHolds); err != nil {
		return nil, err
	}
	token := request.Call.Token
	if err := h.people.Check(ctx, token.Area, losses.MadeUpByHold(), body.Persons...); err != nil {
		return nil, refusal(err)
	}
	slices.Sort(body.Persons)
	slices.Sort(body.Holders)
	made, err := h.register.Propose(ctx, request, holds.Hold{
		ID: wire.NewID(), Area: token.Area, Case: body.Case, Persons: body.Persons, Holders: body.Holders,
		ReviewDue: body.ReviewDue.Time,
	}, token.Subject)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusCreated, show(made)), nil
}

// decide confirms, rejects or releases a hold.
func (h legalHolds) decide(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Decision      holds.Decision `json:"decision"`
		Justification string         `json:"justification"`
	}
	if err := read(request, &body); err != nil {
		return nil, err
	}
	if err := require(ctx, h.rights, request, manageHolds); err != nil {
		return nil, err
	}
	token := request.Call.Token
	decided, err := h.register.Decide(ctx, request, holds.Order{
		Area: token.Area, Hold: wire.ID(request.Path["hold"]), Decision: body.Decision, By: token.Subject,
		Justification: body.Justification,
	})
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, show(decided)), nil
}

// get returns one hold of the area.
func (h legalHolds) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := require(ctx, h.rights, request, readHolds); err != nil {
		return nil, err
	}
	found, err := h.register.Find(ctx, request.Call.Token.Area, wire.ID(request.Path["hold"]))
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, show(found)), nil
}

// list returns the register of the area.
func (h legalHolds) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := require(ctx, h.rights, request, readHolds); err != nil {
		return nil, err
	}
	found, err := h.register.List(ctx, request.Call.Token.Area)
	if err != nil {
		return nil, err
	}
	shown := make([]legalHold, len(found))
	for index, each := range found {
		shown[index] = show(each)
	}
	return server.JSON(http.StatusOK, shown), nil
}

// check tells a component which holds keep data of a person. Without an answer it keeps the data.
func (h legalHolds) check(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forHolders(request); err != nil {
		return nil, err
	}
	found, err := h.register.Keeping(ctx, wire.Pseudonym(request.Query.Get("pseudonym")))
	if err != nil {
		return nil, refusal(err)
	}
	shown := make([]holdReference, len(found))
	for index, each := range found {
		shown[index] = holdReference{each.ID, each.Holders, wire.At(each.Since)}
	}
	return server.JSON(http.StatusOK, shown), nil
}
