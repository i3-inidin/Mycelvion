// Tests of tokens for components themselves, and of what happens when a token cannot be recorded or
// signed.

package tokens_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// ownAccount is a request of a component for itself.
func ownAccount(name string) tokens.Request {
	return tokens.Request{
		Grant: tokens.OwnAccount, Audience: "k10", Holder: tokens.Holder{Name: name, Key: nextKey},
	}
}

func TestAListedComponentActsOnItsOwnAccount(t *testing.T) {
	b := newBench(t)
	issued, err := b.issue(ownAccount("k09-sharepoint"))
	if err != nil {
		t.Fatal(err)
	}
	token := b.read(issued.Text, "k10")
	if token.Subject != "s-k09-sharepoint" || token.Client != token.Subject || token.AuthTime != 0 {
		t.Errorf("token of %s for %s", token.Subject, token.Client)
	}
	if token.Area != "works" || token.Scope != "read:knowledge write:knowledge" || issued.Life != 5*time.Minute {
		t.Errorf("area %s, scope %q for %s", token.Area, token.Scope, issued.Life)
	}
	narrower := ownAccount("k09-sharepoint")
	narrower.Area, narrower.Scope = "trade", tokens.ParseScope("write:knowledge")
	if issued, err = b.issue(narrower); err != nil {
		t.Fatal(err)
	}
	if token = b.read(issued.Text, "k10"); token.Area != "trade" || token.Scope != "write:knowledge" {
		t.Errorf("area %s, scope %q", token.Area, token.Scope)
	}
}

func TestOnItsOwnAccountAComponentGetsOnlyWhatIsListed(t *testing.T) {
	for name, each := range map[string]struct {
		component string
		change    func(*tokens.Request)
		answer    string
		reason    tokens.Reason
	}{
		"not listed": {"k09", nil, "unauthorized_client", tokens.NotListed},
		"another area": {"k09-sharepoint", func(r *tokens.Request) { r.Area = "board" },
			"invalid_grant", tokens.OtherArea},
		"wider scope": {"k09-sharepoint", func(r *tokens.Request) { r.Scope = tokens.ParseScope("read:model") },
			"invalid_scope", tokens.WiderScope},
	} {
		t.Run(name, func(t *testing.T) {
			b, request := newBench(t), ownAccount(each.component)
			if each.change != nil {
				each.change(&request)
			}
			issued, err := b.issue(request)
			b.expectRefusal(issued, err, each.answer, each.reason, wire.Pseudonym("s-"+each.component))
		})
	}
}

func TestAServiceIsListedOnce(t *testing.T) {
	service := tokens.Service{Name: "k09", Areas: []wire.Area{"works"}, Scope: tokens.NewScope("read:knowledge")}
	if _, err := tokens.NewServices(service, service); err == nil {
		t.Error("a service is listed twice")
	}
	service.Scope = nil
	if _, err := tokens.NewServices(service); err == nil {
		t.Error("a service has no scope")
	}
}

// errDown is the error of a component that does not answer.
var errDown = errors.New("down")

// noSigner is a key service that does not answer.
type noSigner struct{}

func (noSigner) SigningKey(context.Context) (jose.KeyInfo, error) { return jose.KeyInfo{}, errDown }

func (noSigner) Sign(context.Context, jose.KeyInfo, []byte) ([]byte, error) { return nil, errDown }

func TestNoTokenWithoutItsEntryAndNoEntryWithoutItsToken(t *testing.T) {
	b := newBench(t)
	b.silent = errDown
	for _, name := range []string{"k09-sharepoint", "k09"} {
		if issued, err := b.issue(ownAccount(name)); issued != nil || !errors.Is(err, errDown) {
			t.Errorf("without the chain %s gets %+v, %v", name, issued, err)
		}
	}
	b = newBench(t)
	b.signer = noSigner{}
	if issued, err := b.issue(ownAccount("k09-sharepoint")); issued != nil || !errors.Is(err, errDown) {
		t.Errorf("without a signature: %+v, %v", issued, err)
	}
	if len(b.decisions) != 0 {
		t.Errorf("recorded %+v", b.decisions)
	}
}

func TestAScopeIsASet(t *testing.T) {
	if scope := tokens.ParseScope(" write:model  read:model write:model "); scope.String() != "read:model write:model" {
		t.Errorf("scope %q", scope)
	}
	if scope := tokens.ParseScope(""); len(scope) != 0 || scope.String() != "" {
		t.Errorf("scope %q", scope)
	}
}
