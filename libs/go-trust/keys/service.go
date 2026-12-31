// Package keys uses the key service K18 (K18 LLD 4; contract k18.key-service.v1): signatures for the
// purposes of a component, verification keys and data keys. Private keys never leave K18. A component
// names a purpose and never an algorithm; K18 answers or the component halts.
package keys

import (
	"context"
	_ "embed"
	"fmt"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	timeout = 5 * time.Second
	// readPurpose is the purpose of reading verification keys, which belongs to no single run.
	readPurpose = "system.verification-keys"
)

//go:embed generated/k18.key-service.v1.json
var keyContract []byte

// Contract is the interface of K18.
var Contract = contract.MustLoad(keyContract)

// Provider describes K18 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k18", Address: address, Contract: Contract, Failure: "halted.keys", Timeout: timeout,
	}
}

// Service is a component's access to its keys.
type Service struct {
	calls     *client.Client
	catalogue *problem.Catalogue

	mu   sync.Mutex
	sets map[string]*Cache
}

// NewService returns the service for a component. The client is one for Provider; the catalogue is
// the component's own.
func NewService(calls *client.Client, catalogue *problem.Catalogue) *Service {
	return &Service{calls: calls, catalogue: catalogue, sets: map[string]*Cache{}}
}

// KeySet returns the verification keys of a purpose, at most five minutes old.
func (s *Service) KeySet(ctx context.Context, purpose string) (jose.KeySet, error) {
	return s.cache(purpose).KeySet(ctx)
}

// Published returns the way to check signatures of a purpose: with the keys that are known, and once more with
// newer ones when the key is unknown, because it can be new (K18 LLD 4.7). When K18 does not say which keys count,
// the error is jose.ErrNoKeys: that is a halt and no refusal.
func (s *Service) Published(purpose string) jose.Keys {
	return s.cache(purpose).Check
}

// KeySetSince returns the verification keys of a purpose as they were at a time or later. It is for many
// signatures that are checked together, and for a component that passes the keys on; everybody else uses Published.
func (s *Service) KeySetSince(ctx context.Context, purpose string, since time.Time) (jose.KeySet, error) {
	return s.cache(purpose).KeySetSince(ctx, since)
}

// cache returns the cache for a purpose.
func (s *Service) cache(purpose string) *Cache {
	s.mu.Lock()
	defer s.mu.Unlock()
	cache, known := s.sets[purpose]
	if !known {
		cache = NewCache(func(ctx context.Context) (jose.KeySet, error) { return s.read(ctx, purpose) })
		s.sets[purpose] = cache
	}
	return cache
}

// read gets the key set of a purpose from K18.
func (s *Service) read(ctx context.Context, purpose string) (jose.KeySet, error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(readPurpose))
	defer cancel()
	output, err := s.calls.Call(ctx, "jwksForPurpose", client.Input{Path: map[string]string{"purpose": purpose}}, nil)
	if err != nil {
		return jose.KeySet{}, err
	}
	set, err := jose.ParseKeySet(output.Body)
	if err != nil {
		return jose.KeySet{}, s.unusable(fmt.Errorf("keys of %s: %w", purpose, err))
	}
	return set, nil
}

// account returns the context for a purpose. K18 decides by the certificate; only the rings of a
// person need that person's token (K18 LLD 4.3), so no other call takes one along.
func account(ctx context.Context, purpose string) (context.Context, context.CancelFunc) {
	if purpose == "k12.user" || purpose == "k02.order" {
		return context.WithCancel(ctx)
	}
	return callctx.OnOwnAccount(ctx)
}

// unusable reports an answer of K18 that has the right form and still cannot be used.
func (s *Service) unusable(err error) error {
	return s.catalogue.New("internal.bad_response", problem.WithCause(err))
}

// defect reports an error of the component itself.
func (s *Service) defect(err error) error {
	return s.catalogue.New("internal.unexpected", problem.WithCause(err))
}
