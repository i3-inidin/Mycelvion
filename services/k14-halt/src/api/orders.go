// What people and K21 do with halts (K14 LLD 3.2 to 3.4).

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

// usualLimit is the number of halts in a list without the parameter limit.
const usualLimit = 100

// listHalts returns the halts that a person may see.
func (s *Service) listHalts(ctx context.Context, request *server.Request) (*server.Answer, error) {
	page := orders.Page{
		Phase:  halts.Phase(request.Query.Get("state")),
		Before: wire.ID(request.Query.Get("before")),
		Limit:  usualLimit,
	}
	if text := request.Query.Get("limit"); text != "" {
		var err error
		if page.Limit, err = strconv.Atoi(text); err != nil {
			return nil, err // the contract allows numbers only
		}
	}
	found, err := s.people.List(ctx, request.Call, page)
	return answer(http.StatusOK, found, err)
}

// listHaltScopes returns what a person may halt and release.
func (s *Service) listHaltScopes(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, err := s.people.Scopes(ctx, request.Call)
	return answer(http.StatusOK, found, err)
}

// getHalt returns one halt with its signed release.
func (s *Service) getHalt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	halt, err := s.people.Get(ctx, request.Call, wire.ID(request.Path["halt"]))
	return answer(http.StatusOK, halt, err)
}

// orderHalt halts something.
func (s *Service) orderHalt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	wish := orders.Wish{Key: request.Header.Get("Idempotency-Key")}
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	halt, err := s.people.Order(ctx, request.Call, wish)
	return answer(http.StatusCreated, halt, err)
}

// confirmHalt takes the consent of the second person to a halt.
func (s *Service) confirmHalt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Revision int `json:"revision"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	halt, err := s.people.Confirm(ctx, request.Call, wire.ID(request.Path["halt"]), body.Revision)
	return answer(http.StatusOK, halt, err)
}

// releaseHalt takes a person's consent to the end of a halt.
func (s *Service) releaseHalt(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Revision      int    `json:"revision"`
		Justification string `json:"justification"`
		Minutes       int    `json:"observation_minutes"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	halt, err := s.people.Release(ctx, request.Call, wire.ID(request.Path["halt"]), orders.Consent{
		Revision: body.Revision, Justification: body.Justification, Minutes: body.Minutes,
	})
	return answer(http.StatusOK, halt, err)
}

// answer returns a result, or the error in the form of the contract. An error of K03 or K18 has it
// already.
func answer(status int, result any, err error) (*server.Answer, error) {
	if err == nil {
		return server.JSON(status, result), nil
	}
	var fault halts.Fault
	var refused *orders.Refused
	_, complete := problem.As(err)
	switch {
	case complete:
		return nil, err
	case errors.Is(err, halts.ErrNoMajority):
		return nil, Catalogue.New("halted.no_majority", problem.WithCause(err))
	case errors.As(err, &fault):
		return nil, Catalogue.New(string(fault), problem.WithCause(err))
	case errors.As(err, &refused):
		options := []problem.Option{problem.WithCause(err)}
		if refused.Evidence != nil {
			options = append(options, problem.WithEvidence(*refused.Evidence))
		}
		return nil, Catalogue.New("forbidden.denied", options...)
	}
	return nil, err
}
