package revocations_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations/revocationstest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// start returns a stand-in for K19 and how K14 has it revoke tokens.
func start(t *testing.T) (*revocationstest.Service, deliver.Revoke) {
	t.Helper()
	kernel := trusttest.New(t)
	service := revocationstest.Start(t, kernel)
	itself := kernel.Issuer.Session(callctx.Token{Subject: halts.Itself})
	return service, revocations.At(kernel.Client("k14", revocations.Provider(service.Address), itself))
}

// of returns the follow-up of a halt.
func of(scope halts.Scope, target string) halts.Revocation {
	return halts.Revocation{Halt: wire.NewID(), Since: wire.Now(), Scope: scope, Target: target}
}

// Every scope with action tokens is revoked as the contract of K19 has it, on K14's own account.
func TestScopes(t *testing.T) {
	service, revoke := start(t)
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	one := string(wire.NewID())
	for _, each := range []halts.Revocation{
		of(halts.Installation, ""), of(halts.Area, "sales"), of(halts.Agent, "a-01h2xcejqtf2nbrexx3vqjhp41"),
		of(halts.Tool, "mail/send"), of(halts.ActionType, "mail.send"), of(halts.Task, one), of(halts.Token, one),
	} {
		if err := revoke(ctx, each); err != nil {
			t.Errorf("%s: %v", each.Scope, err)
			continue
		}
		orders := service.Orders()
		want := revocationstest.Order{
			Scope: string(each.Scope), Target: each.Target, Reason: "halt", Run: call.Run, Subject: halts.Itself,
		}
		if got := orders[len(orders)-1]; got != want {
			t.Errorf("K19 was asked for %+v, expected %+v", got, want)
		}
	}
}

// What K19 does not do is an error with its origin. Only a token that it does not know is no matter.
func TestFailures(t *testing.T) {
	service, revoke := start(t)
	ctx := servicetest.Run(t)
	for reason, want := range map[string]string{
		"halted.provider":       "k14.halted.provider",
		"unavailable.not_built": "k14.unavailable.not_built",
		"forbidden.identity":    "k14.forbidden.denied",
		"internal.unexpected":   "k14.unavailable.provider",
	} {
		service.Fail(reason)
		for _, each := range []halts.Revocation{of(halts.Tool, "mail/send"), of(halts.Token, string(wire.NewID()))} {
			err := revoke(ctx, each)
			if found, complete := problem.As(err); !complete || found.Code != want {
				t.Errorf("%s for %s: %v", reason, each.Scope, err)
			}
			if received, answered := client.Received(err); !answered || received.Code != "k19."+reason {
				t.Errorf("%s for %s came from %v", reason, each.Scope, received)
			}
		}
	}
	service.Fail("invalid.not_found")
	if err := revoke(ctx, of(halts.Token, string(wire.NewID()))); err != nil {
		t.Errorf("a token that K19 does not know: %v", err)
	}
	if err := revoke(ctx, of(halts.Tool, "mail/send")); err == nil {
		t.Error("a scope that K19 refuses counts as revoked")
	}
}
