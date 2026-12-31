// The way of the customer's IDM through K01 to the directory of K02 (K01 LLD part 4, 5; contract
// k02.scim.v1). K01 does not know who is calling: only K02 can check the token, and it decides everything.

package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

const (
	// provisioningPurpose is the purpose of what an IDM sends, and idmCaller what the log calls it.
	provisioningPurpose = "system.provisioning"
	idmCaller           = "outside-idm"
	// scimMedia is the media type of SCIM, and scimErrors the schema of its errors (RFC 7644, 3.12).
	scimMedia  = "application/scim+json"
	scimErrors = "urn:ietf:params:scim:api:messages:2.0:Error"
)

// DirectoryProvider describes the unit of K02 that takes what an IDM pushes.
func DirectoryProvider(address string) client.Provider {
	return client.Provider{Workload: "k02-directory", Address: address, Contract: Directory, Timeout: passTime}
}

// provisioned returns the contract with everything that answers an IDM. It also works during a halt, as
// K02 does: whoever has left must lose their rights at once.
func provisioned(calls *client.Client) server.Provided {
	handler := func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		return passToDirectory(ctx, calls, request)
	}
	made := server.Provided{
		Contract: Directory, Outside: fromIDM, Forms: map[string]server.Form{}, Handlers: server.Handlers{},
	}
	for _, operation := range Directory.Operations() {
		made.DuringHalt = append(made.DuringHalt, operation.ID)
		made.Forms[operation.ID] = asSCIM(operation)
		made.Handlers[operation.ID] = handler
	}
	return made
}

// fromIDM lets in whoever shows a token, whatever it is worth. Without one, nobody has to ask K02.
func fromIDM(request *http.Request) (callctx.Call, error) {
	call := callctx.NewCall(provisioningPurpose)
	scheme, shown, _ := strings.Cut(request.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(shown) == "" {
		return call, Catalogue.New("forbidden.signed_out")
	}
	call.Caller = idmCaller
	return call, nil
}

// passToDirectory lets K02 answer. It gets what its contract names and has the token of the IDM, and
// nothing else that came from outside. The answer goes back as it is, also a refusal: K02 writes it for
// the administrator of the IDM.
func passToDirectory(
	ctx context.Context, calls *client.Client, request *server.Request,
) (*server.Answer, error) {
	given, err := calls.Call(ctx, request.Operation.ID, client.Input{
		Path: request.Path, Query: known(request, "query", request.Query),
		Header: http.Header{"Authorization": {request.Header.Get("Authorization")}},
		Raw:    request.Body, MediaType: request.MediaType,
	}, nil)
	var refusal *client.Declared
	if errors.As(err, &refusal) {
		return inSCIM(&server.Answer{Status: refusal.Status, Raw: refusal.Body}), nil
	}
	if err != nil {
		return nil, err
	}
	answer := inSCIM(&server.Answer{Status: given.Status, Raw: given.Body})
	if place := given.Header.Get("Location"); place != "" {
		answer.WithHeader("Location", place)
	}
	return answer, nil
}

// asSCIM returns the form of K01's own errors for an operation of SCIM. What the contract has no such
// answer for stays a problem, as short as every other one that leaves.
func asSCIM(operation *contract.Operation) server.Form {
	return func(failure *problem.Problem) *server.Answer {
		status, said := failure.Status, map[string]any{"schemas": []string{scimErrors}, "detail": failure.Title}
		switch {
		case failure.Class == problem.Forbidden:
			status = http.StatusUnauthorized
		case status == http.StatusBadRequest:
			said["scimType"], said["detail"] = "invalidSyntax", cmp.Or(failure.Detail, failure.Title)
		}
		number := strconv.Itoa(status)
		if _, declared := operation.Responses[number]; !declared {
			return door.Problem(failure)
		}
		said["status"] = number
		return inSCIM(&server.Answer{Status: status, Body: said})
	}
}

// inSCIM gives an answer the media type of SCIM. Whoever is not let in learns how to prove who they are.
func inSCIM(answer *server.Answer) *server.Answer {
	answer.MediaType = scimMedia
	if answer.Status == http.StatusUnauthorized {
		answer.WithHeader("WWW-Authenticate", "Bearer")
	}
	return answer
}
