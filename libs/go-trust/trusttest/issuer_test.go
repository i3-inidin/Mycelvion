// Tests of whose tokens the stand-ins take.

package trusttest_test

import (
	"context"
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// unitTokens are the tokens of the real K02, which signs with its key in the vault.
type unitTokens struct {
	issuer string
	signer jose.Signer
	key    *jose.LocalSigner
}

// Token implements client.Tokens.
func (u unitTokens) Token(
	ctx context.Context, _ callctx.Call, audience string,
) (string, *jose.LocalSigner, error) {
	now := time.Now()
	payload, err := json.Marshal(callctx.Token{
		Issuer: u.issuer, Subject: person, Audience: audience, Client: "s-k05",
		Scope: "read:knowledge", Area: "default", ID: wire.NewID(),
		AuthTime: now.Unix(), IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix(),
		Confirmation: callctx.Confirmation{Thumbprint: u.key.Public().Thumbprint()},
	})
	if err != nil {
		return "", nil, err
	}
	text, err := jose.SignCompact(ctx, u.signer, jose.Header{Type: "at+jwt"}, payload)
	return text, u.key, err
}

func TestTheStandInsTakeTheTokensOfTheRealK02(t *testing.T) {
	kernel := trusttest.New(t)
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	vault := keys.NewService(
		kernel.Client("k02", keys.Provider(kernel.Vault.Address), nil), servicetest.Catalogue(t, "k02"))
	calls := kernel.Client("k05", decision.Provider(kernel.Rules.Address), unitTokens{
		issuer: kernel.Issuer.Address, signer: vault.Signer("k02.access-token"), key: key,
	})
	_, err = decision.NewClient(calls, servicetest.Catalogue(t, "k05")).Decide(servicetest.Run(t), decision.Question{
		Action: "read", Resource: decision.Resource{Type: "KnowledgeSpace", ID: "handbook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked := kernel.Rules.Asked(); len(asked) != 1 || asked[0].Subject != person {
		t.Errorf("asked %+v", asked)
	}
}
