// Package secrets gives a unit the credentials with which it signs in to systems outside of the
// installation (ADR-0038; K18 LLD part 3, 3). It reads them from K18 when a call needs them, keeps them
// only in memory and gives them up when their time is over or K18 says that they have changed.
package secrets

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	keeper  = "k18-secrets"
	reading = "readSecretValue"
	purpose = "system.secret-read"
	// timeout bounds a question to K18.
	timeout = 5 * time.Second
	// missing is the reason with which a unit ends a call when K18 has no credential for it.
	missing = "unavailable.credential"
)

var (
	//go:embed generated/k18.secrets.v1.json
	secretsText []byte
	//go:embed generated/k18.events.v1.json
	eventsText []byte
)

var (
	// Contract is the interface of K18 for credentials.
	Contract = contract.MustLoad(secretsText)
	// Events is the contract with the event k18.secret.changed.
	Events = contract.MustLoad(eventsText)
	// Watched is the subject on which K18 tells changes. A unit that connects has it under watches in
	// its unit.json.
	Watched = transport.Follow{Provider: Events, Subject: "mycelvion.k18.secrets"}
)

// Connect returns the credentials of a unit. Nothing is read before a call needs it, so the unit starts
// without K18; the calls that need a credential then end with halted.keys. The error catalogue of the
// component must have unavailable.credential for those that K18 does not have.
func Connect(base *unit.Base, bus *events.Bus) (*Store, error) {
	provider := client.Provider{
		Workload: keeper, Address: base.Settings.Address("K18_SECRETS_ADDRESS"), Contract: Contract,
		Failure: "halted.keys", Timeout: timeout,
	}
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	owner := base.Name.Component
	if _, known := base.Catalogue.Entry(missing); !known {
		return nil, fmt.Errorf("the error catalogue of %s has no %s", owner, missing)
	}
	calls := client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
	store := newStore(owner, question(calls, owner, base.Catalogue), base.Catalogue)
	if err := bus.Watch(Watched.Provider, Watched.Subject, store.receive); err != nil {
		return nil, err
	}
	return store, nil
}

// question returns how K18 is asked for a credential of a unit. The question belongs to the run of the call
// that needs the credential, but it is asked for everybody who waits for the same one: it carries no token,
// and the end of that call does not end it.
func question(calls *client.Client, owner string, failures *problem.Catalogue) ask {
	return func(ctx context.Context, name string) (string, time.Duration, error) {
		call, inRun := callctx.From(ctx)
		if !inRun {
			return "", 0, errors.New("a credential is read outside of a run")
		}
		call.Purpose, call.Token, call.Deadline = purpose, nil, time.Time{}
		ctx, end := callctx.With(context.WithoutCancel(ctx), call)
		defer end()
		var answer struct {
			Value string `json:"value"`
			Keep  int    `json:"cache_max_s"`
		}
		path := map[string]string{"owner": owner, "name": name}
		_, err := calls.Call(ctx, reading, client.Input{Path: path}, &answer)
		received, answered := client.Received(err)
		switch {
		case answered && (received.Class == problem.Forbidden || received.Class == problem.Invalid):
			return "", 0, failures.New(missing, problem.Via(keeper, reading, received))
		case err != nil:
			return "", 0, err
		case answer.Value == "":
			return "", 0, failures.New(missing, problem.WithCause(fmt.Errorf("the value of %s is empty", name)))
		}
		return answer.Value, time.Duration(answer.Keep) * time.Second, nil
	}
}
