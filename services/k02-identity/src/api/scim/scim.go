// Package scim answers the requests with which the customer's IDM pushes its people (K02 LLD 6.1;
// contract k02.scim.v1, RFC 7643 and RFC 7644).
package scim

import (
	"context"
	"embed"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
)

const (
	// purpose is that of the runs in which an IDM changes the directory.
	purpose   = "system.provisioning"
	mediaType = "application/scim+json"
)

var (
	//go:embed generated/k02.scim.v1.json
	contractText []byte
	//go:embed documents/*.json
	documents embed.FS
)

// Contract is the contract k02.scim.v1.
var Contract = contract.MustLoad(contractText)

// Service answers the IDMs of an installation.
type Service struct {
	address   string
	directory *directory.Directory
	idms      *push.Connections
}

// New returns the service. The address is the public one of K02; every resource has its own below it.
func New(address string, people *directory.Directory, idms *push.Connections) *Service {
	return &Service{address: address, directory: people, idms: idms}
}

// Provided returns the contract with everything that answers it.
func (s *Service) Provided() server.Provided {
	forms := map[string]server.Form{}
	for _, operation := range Contract.Operations() {
		forms[operation.ID] = inOwnForm
	}
	return server.Provided{
		Contract: Contract, Forms: forms, Outside: s.caller,
		Handlers: server.Handlers{
			"getServiceProviderConfig": published("service-provider-config"),
			"listResourceTypes":        published("resource-types"),
			"listSchemas":              published("schemas"),
			"listUsers":                s.listUsers,
			"createUser":               s.createUser,
			"getUser":                  s.getUser,
			"replaceUser":              s.replaceUser,
			"changeUser":               s.changeUser,
			"deleteUser":               s.deleteUser,
		},
	}
}

// caller knows an IDM by the bearer token of its connection.
func (s *Service) caller(request *http.Request) (callctx.Call, error) {
	scheme, token, _ := strings.Cut(request.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return callctx.Call{}, push.ErrToken
	}
	idm, err := s.idms.Of(strings.TrimSpace(token), time.Now())
	if err != nil {
		return callctx.Call{}, err
	}
	call := callctx.NewCall(purpose)
	call.Caller = idm.ID
	return call, nil
}

// published answers with a document that is the same for everybody.
func published(name string) server.Handler {
	return func(context.Context, *server.Request) (*server.Answer, error) {
		text, err := documents.ReadFile("documents/" + name + ".json")
		if err != nil {
			return nil, err
		}
		return &server.Answer{Status: http.StatusOK, Raw: text, MediaType: mediaType}, nil
	}
}

// answer returns a resource, a list or an error.
func answer(status int, body map[string]any) *server.Answer {
	return &server.Answer{Status: status, Body: body, MediaType: mediaType}
}
