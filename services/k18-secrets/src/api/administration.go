// The operations with which people see and change secrets (K18 LLD part 3, 4). None of them returns a
// value.

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	// manage is the right to see a secret and to change it.
	manage = "secret.manage"
	// atOnce is how many secrets K03 decides about in one call.
	atOnce = 1000
	// itself is the workload of this unit. It holds no secret.
	itself = "k18-secrets"
	// every stands for all secrets of an owner. No secret can have this name.
	every = "*"
)

// errProxy is why a request does not count that no person makes by themself.
var errProxy = errors.New("no person acts by themself")

// Rights asks K03.
type Rights interface {
	// Require returns an error when the answer is no.
	Require(ctx context.Context, question decision.Question) error
	DecideAll(ctx context.Context, action string, resources []decision.Resource) (decision.Batch, error)
}

// administration answers people.
type administration struct {
	secrets *secrets.Administration
	rights  Rights
}

// Administration returns the handlers for people.
func Administration(kept *secrets.Administration, rights Rights) server.Handlers {
	made := &administration{kept, rights}
	return server.Handlers{
		"listSecrets": made.list, "getSecret": made.get, "putSecretVersion": made.put,
		"destroySecretVersions": made.destroy,
	}
}

// list returns the secrets that the person may manage. When it has none for them, K03 says whether they may
// manage any at all. The question is the same whether there are secrets of others or not, so the answer
// does not tell.
func (a *administration) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if !actsAlone(request) {
		return nil, Catalogue.New("forbidden.denied", problem.WithCause(errProxy))
	}
	found, err := a.secrets.List(ctx, request.Query.Get("owner"))
	if err != nil {
		return nil, err
	}
	allowed := []secrets.Meta{}
	for some := range slices.Chunk(found, atOnce) {
		resources := make([]decision.Resource, len(some))
		for index, one := range some {
			resources[index] = resourceOf(one.Secret)
		}
		decided, err := a.rights.DecideAll(ctx, manage, resources)
		if err != nil {
			return nil, err
		}
		for index, may := range decided.Results {
			if may {
				allowed = append(allowed, some[index])
			}
		}
	}
	if len(allowed) == 0 {
		question := decision.Question{Action: manage, Resource: resourceOf(anyOf(request.Query.Get("owner")))}
		if err := a.rights.Require(ctx, question); err != nil {
			return nil, err
		}
	}
	return server.JSON(http.StatusOK, allowed), nil
}

// anyOf stands for all secrets of an owner. Without one it is this unit, so K03 allows that only to somebody
// who may manage secrets whoever holds them.
func anyOf(owner string) secrets.Secret {
	if owner == "" {
		owner = itself
	}
	return secrets.Secret{Owner: owner, Name: every}
}

// get returns a secret with its versions and why there are any.
func (a *administration) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	secret, _, err := a.admit(ctx, request)
	if err != nil {
		return nil, err
	}
	found, err := a.secrets.Get(ctx, secret)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}

// put stores a new value. Whether the value is in another field is the first question of all, because every
// later one, and every refusal, puts the name into the evidence chain.
func (a *administration) put(ctx context.Context, request *server.Request) (*server.Answer, error) {
	wanted := secrets.NewVersion{Overlap: secrets.StandardOverlap}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	if field := wanted.Misplaced(secretIn(request)); field != "" {
		return nil, Catalogue.New("invalid.request", problem.WithDetail(field))
	}
	secret, by, err := a.admit(ctx, request)
	if err != nil {
		return nil, err
	}
	if !isHolder(secret.Owner) {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("owner"))
	}
	made, err := a.secrets.Put(ctx, secret, wanted, by)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, made), nil
}

// destroy takes the values from versions.
func (a *administration) destroy(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Versions []int  `json:"versions"`
		Reason   string `json:"reason"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	secret, by, err := a.admit(ctx, request)
	if err != nil {
		return nil, err
	}
	left, err := a.secrets.Destroy(ctx, secret, body.Versions, body.Reason, by)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, left), nil
}

// admit returns the secret of the path and the person behind the call when they may manage it.
func (a *administration) admit(
	ctx context.Context, request *server.Request,
) (secrets.Secret, secrets.Administrator, error) {
	secret, by := secretIn(request), secrets.Administrator{}
	if !actsAlone(request) {
		return secret, by, a.secrets.Refuse(ctx, secret, secrets.ByAgent)
	}
	question := decision.Question{Action: manage, Resource: resourceOf(secret)}
	if err := a.rights.Require(ctx, question); err != nil {
		return secret, by, err
	}
	by.Person, by.SignedIn = request.Call.Token.Subject, time.Unix(request.Call.Token.AuthTime, 0)
	return secret, by, nil
}

// actsAlone reports whether a person has sent the request by themself. A token that names an agent, or
// that belongs to a service account, is refused whatever K03 says (I-22).
func actsAlone(request *server.Request) bool {
	_, found := request.Call.Token.Agent()
	return !found && request.Call.Token.Subject.IsPerson()
}

// resourceOf is what a secret is for K03 (K03 LLD 4.1).
func resourceOf(secret secrets.Secret) decision.Resource {
	return decision.Resource{
		Type: "Secret", ID: secret.ID(), Attributes: map[string]any{"owner": secret.Owner},
	}
}
