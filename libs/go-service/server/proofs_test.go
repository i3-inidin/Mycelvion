// Test of a call whose proof of possession cannot be remembered.

package server_test

import (
	"crypto/mldsa"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The token of such a call counts, so nobody may say that it does not: the caller would look for a fault of its own.
func TestACallWhoseProofFindsNoPlaceIsRefusedAsOverload(t *testing.T) {
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	k02, err := jose.NewLocalSigner("k02.access-token/main@1", private)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := jose.NewKeySet(k02.Public())
	if err != nil {
		t.Fatal(err)
	}
	running := start(t, func(settings *server.Settings) {
		settings.Verifier.Keys, settings.Verifier.Proofs.Limit = keys.Check, 1
		other := httptest.NewRequest(http.MethodGet, "https://k09.test/", nil)
		if err := callctx.Prove(t.Context(), other, k02); err != nil {
			t.Fatal(err)
		}
		if _, err := settings.Verifier.Proofs.Key(other, time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	now := time.Now().Unix()
	claims, err := json.Marshal(callctx.Token{
		Issuer: "https://k02.test", Subject: "p-01jx7k3m9q2w5e8r1t4y6u0i3a", Audience: "k09", Scope: "knowledge:read",
		Area: "sales", Confirmation: callctx.Confirmation{Thumbprint: k02.Public().Thumbprint()}, Client: "s-k05",
		AuthTime: now, IssuedAt: now, Expires: now + 60, ID: wire.NewID(),
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := jose.SignCompact(t.Context(), k02, jose.Header{Type: "at+jwt"}, claims)
	if err != nil {
		t.Fatal(err)
	}
	status, code := running.call("k05", "DELETE", "/v1/notes/1", "", func(request *http.Request) {
		if err := callctx.Authorize(t.Context(), request, token, k02); err != nil {
			t.Error(err)
		}
	})
	if status != http.StatusTooManyRequests || code != "k09.unavailable.overloaded" {
		t.Errorf("status %d, code %q", status, code)
	}
	if running.reached.Load() != 0 {
		t.Error("the call has reached its handler without a proof that counts once")
	}
}
