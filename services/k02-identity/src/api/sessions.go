// The end of a session, and what a client has to know about K02 as a provider (K02 LLD part 4, 4;
// operations endSession and discovery).

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Sessions returns the handler with which K01 ends a session.
func Sessions(sessions *signin.Sessions) server.Handlers {
	return server.Handlers{
		"endSession": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			client := tokens.Holder{Name: request.Call.Caller}.Pseudonym()
			err := sessions.End(ctx, wire.ID(request.Path["session"]), client)
			if errors.Is(err, signin.ErrOtherClient) {
				return nil, Catalogue.New("forbidden.denied", problem.WithCause(err))
			}
			if err != nil {
				return nil, err
			}
			return server.Empty(http.StatusNoContent), nil
		},
	}
}

// metadata is ProviderMetadata in the contract.
type metadata struct {
	Issuer        string   `json:"issuer"`
	Authorize     string   `json:"authorization_endpoint"`
	Push          string   `json:"pushed_authorization_request_endpoint"`
	OnlyPushed    bool     `json:"require_pushed_authorization_requests"`
	Token         string   `json:"token_endpoint"`
	ClientProofs  []string `json:"token_endpoint_auth_methods_supported"`
	Keys          string   `json:"jwks_uri"`
	Grants        []string `json:"grant_types_supported"`
	Responses     []string `json:"response_types_supported"`
	ResponseModes []string `json:"response_modes_supported"`
	Scopes        []string `json:"scopes_supported"`
	Subjects      []string `json:"subject_types_supported"`
	Claims        []string `json:"claims_supported"`
	Prompts       []string `json:"prompt_values_supported"`
	Signatures    []string `json:"id_token_signing_alg_values_supported"`
	KeyProofs     []string `json:"dpop_signing_alg_values_supported"`
	Challenges    []string `json:"code_challenge_methods_supported"`
	NamesIssuer   bool     `json:"authorization_response_iss_parameter_supported"`
	RequestObject bool     `json:"request_uri_parameter_supported"`
}

// Discovery returns the handler of the metadata of K02 at its public address.
func Discovery(issuer string) server.Handlers {
	about := metadata{
		Issuer: issuer, Authorize: issuer + "/v1/authorize", Push: issuer + "/v1/par", OnlyPushed: true,
		Token: issuer + "/v1/token", ClientProofs: []string{"tls_client_auth"}, Keys: issuer + "/v1/jwks",
		Responses: []string{"code"}, ResponseModes: []string{"query"}, Scopes: []string{"openid"},
		Subjects: []string{"public"}, Prompts: []string{"login"}, Signatures: []string{"ML-DSA-65"},
		KeyProofs: []string{"ML-DSA-65"}, Challenges: []string{"S256"}, NamesIssuer: true,
		Claims: []string{"iss", "sub", "aud", "sid", "nonce", "areas", "auth_time", "acr", "amr", "iat", "exp"},
		Grants: []string{
			"authorization_code", "client_credentials", "urn:ietf:params:oauth:grant-type:token-exchange",
		},
	}
	return server.Handlers{
		"discovery": func(context.Context, *server.Request) (*server.Answer, error) {
			return server.JSON(http.StatusOK, about).WithHeader("Cache-Control", keysAge), nil
		},
	}
}
