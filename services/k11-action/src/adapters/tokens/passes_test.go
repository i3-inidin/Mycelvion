// Tests of an action token on its way back.

package tokens_test

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// The executor gets its tokens from here.
var _ execution.Tokens = (*tokens.Tokens)(nil)

// given returns an order for which K19 has given a token, and the token.
func (s *stage) given() (declaration.Order, declaration.Token) {
	s.t.Helper()
	order := s.order(1)
	issued, err := s.issue(order)
	if err != nil {
		s.t.Fatal(err)
	}
	return order, issued
}

// stateOf returns what K19 thinks of the only token it has given.
func (s *stage) stateOf() string { return s.k19.Orders()[0].State }

func TestATokenSaysWhatWasDecided(t *testing.T) {
	s := open(t, 1)
	order, issued := s.given()
	read, err := s.tokens.Read(neighbourstest.Within(t, s.token), issued.Text)
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(read.Expires); left < time.Minute || left > 2*time.Minute {
		t.Errorf("it ends in %s", left)
	}
	read.Expires = time.Time{}
	wanted := execution.Pass{
		ID: issued.ID, Declaration: order.Declaration.ID, Subject: neighbourstest.Anna, Acting: neighbourstest.Clerk,
		Key: neighbourstest.Runtime, Action: "mail.send", Tool: "mail-gateway@1.4.0",
		Target: neighbourstest.Mailbox, Params: order.Declaration.Params,
	}
	if read != wanted {
		t.Errorf("%+v instead of %+v", read, wanted)
	}
}

// signed returns something that the key of a purpose has signed.
func (s *stage) signed(purpose, kind string, says any) string {
	s.t.Helper()
	service := keys.NewService(
		s.kernel.Client("k19", keys.Provider(s.kernel.Vault.Address), nil), servicetest.Catalogue(s.t, "k19"))
	payload, err := json.Marshal(says)
	if err != nil {
		s.t.Fatal(err)
	}
	text, err := jose.SignCompact(servicetest.Run(s.t), service.Signer(purpose), jose.Header{Type: kind}, payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return text
}

func TestOnlyWhatK19HasSignedIsAToken(t *testing.T) {
	s := open(t, 1)
	_, issued := s.given()
	const purpose, kind = "k19.action-token", "mycelvion-action+jwt"
	parts := strings.Split(issued.Text, ".")
	other := strings.Split(s.signed(purpose, kind, map[string]string{"jti": string(issued.ID)}), ".")
	for name, text := range map[string]string{
		"nothing": "", "a word": "token", "the content of another": parts[0] + "." + other[1] + "." + parts[2],
		"without a signature": parts[0] + "." + parts[1] + ".", "a key of K11": s.signed("k11.decision", kind, 1),
		"another type": s.signed(purpose, "at+jwt", 1),
	} {
		if read, err := s.tokens.Read(neighbourstest.Within(t, s.token), text); !errors.Is(err, execution.ErrToken) {
			t.Errorf("%s: %+v, %v", name, read, err)
		}
	}
	// K19 has signed this, but it says too little. That is no fault of the agent.
	_, err := s.tokens.Read(neighbourstest.Within(t, s.token), strings.Join(other, "."))
	if code := codeOf(t, err); code != "k11.internal.bad_response" {
		t.Errorf("a token without its claims: %s", code)
	}
}

// K19 signs at once with a new key when the old one is locked. K11 reads the keys again before it refuses such a
// token, and a token by the locked key counts no more.
func TestATokenByANewKeyIsRead(t *testing.T) {
	s := open(t, 1)
	order, before := s.given()
	ctx := neighbourstest.Within(t, s.token)
	if _, err := s.tokens.Read(ctx, before.Text); err != nil {
		t.Fatal(err)
	}
	s.kernel.Vault.Lock("k19.action-token", "halted.halt")
	s.kernel.Vault.Renew("k19.action-token")
	after, err := s.issue(order)
	if err != nil {
		t.Fatal(err)
	}
	s.kernel.Vault.Fail("halted.provider")
	_, err = s.tokens.Read(ctx, after.Text)
	if code := codeOf(t, err); code != "k11.halted.keys" || errors.Is(err, execution.ErrToken) {
		t.Errorf("while K18 is silent: %v", err)
	}
	s.kernel.Vault.Fail("")
	time.Sleep(2 * time.Second) // K18 is asked again two seconds after it has not answered
	if read, err := s.tokens.Read(ctx, after.Text); err != nil || read.ID != after.ID {
		t.Errorf("by the new key: %+v, %v", read, err)
	}
	if _, err := s.tokens.Read(ctx, before.Text); !errors.Is(err, execution.ErrToken) {
		t.Errorf("by the locked key: %v", err)
	}
}

func TestWithoutKeysNoTokenIsRead(t *testing.T) {
	s := open(t, 1)
	s.kernel.Vault.Fail("halted.provider")
	_, err := s.tokens.Read(neighbourstest.Within(t, s.token), "text")
	if code := codeOf(t, err); code != "k11.halted.keys" {
		t.Error(code)
	}
}

func TestATokenIsUsedOnceForItsParameters(t *testing.T) {
	s := open(t, 1)
	order, issued := s.given()
	ctx := neighbourstest.Within(t, s.token)
	if err := s.tokens.Consume(ctx, issued.ID, wire.SHA256([]byte("another mail"))); err == nil {
		t.Error("it is used for other parameters")
	}
	s.k19.Fail("consume", "halted.provider")
	if err := s.tokens.Consume(ctx, issued.ID, order.Declaration.Params); codeOf(t, err) != "k11.halted.provider" {
		t.Errorf("K19 halts: %v", err)
	}
	s.k19.Fail("consume", "")
	if state := s.stateOf(); state != "reserved" {
		t.Errorf("the token is %s before its use", state)
	}
	if err := s.tokens.Consume(ctx, issued.ID, order.Declaration.Params); err != nil {
		t.Fatal(err)
	}
	if err := s.tokens.Consume(ctx, issued.ID, order.Declaration.Params); err == nil {
		t.Error("it is used twice")
	}
}

// An answer that nobody gets permits nothing, and K19 is not asked again.
func TestALostAnswerPermitsNothing(t *testing.T) {
	s := open(t, 1)
	order, issued := s.given()
	s.k19.Delay("consume", 5*time.Second)
	if err := s.tokens.Consume(s.briefly(), issued.ID, order.Declaration.Params); err == nil {
		t.Error("a lost answer permits the action")
	}
	if state, asked := s.stateOf(), s.k19.Asked("consume"); state != "consumed" || asked != 1 {
		t.Errorf("the token is %s, and K19 was asked %d times", state, asked)
	}
}

func TestAnEndedTokenTellsWhetherItWasUsed(t *testing.T) {
	s := open(t, 1)
	_, issued := s.given()
	ctx := neighbourstest.Within(t, s.token)
	s.k19.Fail("revoke", "halted.provider")
	if _, err := s.tokens.Spent(ctx, issued.ID); codeOf(t, err) != "k11.halted.provider" {
		t.Errorf("K19 halts: %v", err)
	}
	s.k19.Fail("revoke", "")
	if used, err := s.tokens.Spent(ctx, issued.ID); used || err != nil || s.stateOf() != "invalid" {
		t.Errorf("an unused token: %t, %v, now %s", used, err, s.stateOf())
	}
	s.k19.Use(issued.ID)
	if used, err := s.tokens.Spent(ctx, issued.ID); !used || err != nil {
		t.Errorf("a used token: %t, %v", used, err)
	}
	// K19 has given it out, so it has lost what it knew.
	if used, err := s.tokens.Spent(ctx, wire.NewID()); !used || err != nil {
		t.Errorf("a token that K19 has lost: %t, %v", used, err)
	}
}
