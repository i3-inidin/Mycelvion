// Test of the token endpoint when it can remember no further proof of possession (K02 LLD 4.3).

package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

func TestTheTokenEndpointSaysWhenItIsOverloaded(t *testing.T) {
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	proven := func() *http.Request {
		request := httptest.NewRequest(http.MethodPost, "https://k02.test/v1/token", nil)
		if err := callctx.Prove(t.Context(), request, key); err != nil {
			t.Fatal(err)
		}
		return request
	}
	endpoint := &tokenEndpoint{proofs: callctx.Proofs{Limit: 1}}
	if _, err := endpoint.proofs.Key(proven(), time.Now()); err != nil {
		t.Fatal(err)
	}
	answer, err := endpoint.token(t.Context(), &server.Request{
		Original: proven(), Call: callctx.Call{Caller: "k12"}, Body: []byte("grant_type=client_credentials"),
	})
	var failure *problem.Problem
	if answer != nil || !errors.As(err, &failure) || failure.Code != "k02.unavailable.overloaded" {
		t.Fatalf("answer %v, %v", answer, err)
	}
	if told := OAuth(failure); told == nil || told.Status != http.StatusServiceUnavailable {
		t.Errorf("the caller is told %+v", told)
	}
}
