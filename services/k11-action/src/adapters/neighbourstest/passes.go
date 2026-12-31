// K19: what it signs for an attempt, and the use and the end of that.

package neighbourstest

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
)

// ends returns when the token of an order ends.
func (o *Order) ends() time.Time {
	return o.Issued.Add(time.Duration(o.Decided.Lifetime) * time.Second)
}

// says returns the content of the token of an order.
func (o *Order) says() map[string]any {
	decided := o.Decided
	said := map[string]any{
		"iss": "https://mycelvion.example.org", "jti": o.Token, "sub": decided.Subject, "area": decided.Area,
		"purpose": decided.Purpose, "cnf": callctx.Confirmation{Thumbprint: o.Runtime}, "stp": decided.Step,
		"action": decided.Action, "tool": decided.Tool, "target": decided.Target, "mode": "write",
		"params": decided.Parameters,
		"decisions": map[string]wire.ID{
			"k03": decided.Access, "k16": decided.Reservation, "k11": decided.Declaration,
		},
		"versions": map[string]string{"policy": decided.Policy, "rulebook": decided.Rulebook},
		"epoch":    1, "iat": o.Issued.Unix(), "exp": o.ends().Unix(),
	}
	if o.actor != nil {
		said["act"] = o.actor
	}
	if o.RetryOf != nil {
		said["retry_of"] = o.RetryOf
	}
	return said
}

// sign returns the token of an order.
func (s *Tokens) sign(ctx context.Context, order *Order) (string, error) {
	payload, err := json.Marshal(order.says(), json.Deterministic(true))
	if err != nil {
		return "", err
	}
	if err := tokens.Pass.CheckDocument(payload); err != nil {
		return "", err
	}
	return jose.SignCompact(ctx, s.keys.Signer(tokenPurpose), jose.Header{Type: tokenType}, payload)
}

// state returns what K19 says about the token of an order.
func (o *Order) state() map[string]any {
	return map[string]any{"jti": o.Token, "state": o.State, "epoch": 1, "expires": wire.At(o.ends())}
}

// consume answers the operation of the same name.
func (s *Tokens) consume(_ context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Parameters wire.Hash `json:"params"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.find(func(each *Order) bool { return string(each.Token) == request.Path["jti"] })
	switch {
	case found == nil || found.State != "reserved" || time.Now().After(found.ends()):
		return nil, s.catalogue.New("conflict.token_state")
	case found.Decided.Parameters != wanted.Parameters:
		return nil, s.catalogue.New("conflict.mismatch")
	}
	found.State = "consumed"
	return server.JSON(http.StatusOK, found.state()), nil
}

// revoke answers the operation of the same name.
func (s *Tokens) revoke(_ context.Context, request *server.Request) (*server.Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.find(func(each *Order) bool { return string(each.Token) == request.Path["jti"] })
	if found == nil {
		return nil, s.catalogue.New("invalid.not_found")
	}
	if found.State != "consumed" {
		found.State = "invalid"
	}
	left := found.state()
	if found.State == "invalid" {
		left["reason"] = "withdrawn"
	}
	return server.JSON(http.StatusOK, left), nil
}
