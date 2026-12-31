// Package tokens gets access tokens from K02 for the calls of a component, and has what is needed to
// verify the tokens of its callers (K02 LLD 4 to 6; contract k02.identity.v1).
package tokens

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"net/url"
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
	// reserve is the time a token must still be valid to be used again.
	reserve = 30 * time.Second
	// maxHeld bounds the tokens that are kept for further calls.
	maxHeld = 10_000

	formType  = "application/x-www-form-urlencoded"
	exchange  = "urn:ietf:params:oauth:grant-type:token-exchange"
	inputType = "urn:ietf:params:oauth:token-type:access_token"
)

//go:embed generated/k02.identity.v1.json
var identityContract []byte

// Contract is the interface of K02.
var Contract = contract.MustLoad(identityContract)

// Provider describes K02 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k02", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Source gets the tokens a component needs to call others. With a person's token in the call it asks
// for one for the next component (RFC 8693); the person stays the subject, and nothing is added to
// their rights. Without one it asks for a token of the component itself (RFC 6749, 4.4), in the area that
// the call names.
type Source struct {
	endpoint  Endpoint
	catalogue *problem.Catalogue
	key       *jose.LocalSigner

	mu   sync.Mutex
	held map[string]held
}

// held is a token that can be used for further calls.
type held struct {
	text    string
	expires time.Time
}

// NewSource returns a source. The client is one for Provider at the same address, without a source of
// tokens itself; all tokens are bound to the key, which should never leave the memory of the unit.
func NewSource(
	calls *client.Client, address string, catalogue *problem.Catalogue, key *jose.LocalSigner,
) *Source {
	return &Source{
		endpoint: Endpoint{Calls: calls, Address: address}, catalogue: catalogue, key: key, held: map[string]held{},
	}
}

// Token implements client.Tokens.
func (s *Source) Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	form, basis := url.Values{"audience": {audience}}, ""
	if call.Token != nil {
		basis = string(call.Token.ID)
		form.Set("grant_type", exchange)
		form.Set("subject_token", call.Token.Signed())
		form.Set("subject_token_type", inputType)
	} else {
		form.Set("grant_type", "client_credentials")
		if call.Area != "" {
			basis = "area " + string(call.Area)
			form.Set("area", string(call.Area))
		}
	}
	name := basis + "/" + audience
	if text, found := s.find(name); found {
		return text, s.key, nil
	}
	started := time.Now()
	var answer struct {
		Token     string `json:"access_token"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := s.request(ctx, form, &answer); err != nil {
		return "", nil, err
	}
	s.keep(name, held{answer.Token, started.Add(time.Duration(answer.ExpiresIn) * time.Second)})
	return answer.Token, s.key, nil
}

// request asks the token endpoint for a token that is bound to the source's key. When K02 refuses, it does
// not say why; its problem names the entry in the evidence chain that does.
func (s *Source) request(ctx context.Context, form url.Values, answer any) error {
	err := s.endpoint.Ask(ctx, s.key, form, answer)
	var refused *client.Declared
	if errors.As(err, &refused) && refused.Status < http.StatusInternalServerError {
		denied := []problem.Option{problem.WithCause(err)}
		if refused.Problem != nil {
			denied = []problem.Option{problem.Via("k02", "token", refused.Problem), problem.WithCause(err)}
		}
		return s.catalogue.New("forbidden.denied", denied...)
	}
	return err
}

// find returns a token that is still valid for long enough.
func (s *Source) find(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, known := s.held[name]
	return token.text, known && time.Until(token.expires) > reserve
}

// keep stores a token for further calls. A full store is emptied, because every token can be had
// again.
func (s *Source) keep(name string, token held) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.held) >= maxHeld {
		for other, old := range s.held {
			if time.Until(old.expires) <= reserve {
				delete(s.held, other)
			}
		}
	}
	if len(s.held) >= maxHeld {
		clear(s.held)
	}
	s.held[name] = token
}
