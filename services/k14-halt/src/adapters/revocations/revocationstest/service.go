// Package revocationstest plays K19 for the tests of what K14 orders there. It serves the real contract
// over real connections.
package revocationstest

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations"
)

// Order is what K19 was asked to revoke.
type Order struct {
	Scope  string `json:"scope"`
	Target string `json:"target"`
	Reason string `json:"reason"`
	// Run and Subject come from the call and its access token.
	Run     wire.ID        `json:"-"`
	Subject wire.Pseudonym `json:"-"`
}

// Service stands in for K19.
type Service struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	orders    []Order
	failure   string
}

// Start starts the stand-in in a test installation.
func Start(t *testing.T, kernel *trusttest.Kernel) *Service {
	t.Helper()
	service := &Service{catalogue: servicetest.Catalogue(t, "k19")}
	service.Address = kernel.Serve("k19", server.Settings{
		Catalogue: service.catalogue,
		Verifier:  kernel.Issuer.Verifier("k19"),
		Provided: []server.Provided{{Contract: revocations.Contract, Handlers: server.Handlers{
			"revoke": service.revoke, "revokeBulk": service.revokeBulk,
		}}},
	})
	return service
}

// Fail lets every order fail with a reason such as unavailable.not_built; an empty reason ends that.
func (s *Service) Fail(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = reason
}

// Orders returns what was revoked so far.
func (s *Service) Orders() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.orders)
}

// take notes an order, unless all of them have to fail.
func (s *Service) take(request *server.Request, order Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != "" {
		return s.catalogue.New(s.failure)
	}
	order.Run, order.Subject = request.Call.Run, request.Call.Token.Subject
	s.orders = append(s.orders, order)
	return nil
}

// revoke answers for a single token.
func (s *Service) revoke(_ context.Context, request *server.Request) (*server.Answer, error) {
	id := request.Path["jti"]
	order := Order{Scope: "token", Target: id}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	if err := s.take(request, order); err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{"jti": id, "state": "invalid", "epoch": 1}), nil
}

// revokeBulk answers for everything in a scope.
func (s *Service) revokeBulk(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order Order
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	if err := s.take(request, order); err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{"revoked": 1}), nil
}
