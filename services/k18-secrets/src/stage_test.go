// The stage of the tests: the running unit with a real database, a real event transport and K10 as the
// holder of a credential. The trust kernel are stand-ins.

package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	administrator = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	employee      = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")

	holder  = "k10-adapter"
	because = "the provider has sent us another one"

	patience = 20 * time.Second
)

var (
	// models is the credential of a provider of models, mail one of a unit that no test runs.
	models = secrets.Secret{Owner: holder, Name: "models"}
	mail   = secrets.Secret{Owner: "k01-front", Name: "mail"}

	// changes is the subject with the news for holders.
	changes = transport.Follow{Provider: api.Events, Subject: "mycelvion.k18.secrets"}
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	settings map[string]string

	mu    sync.Mutex
	heard []secrets.News
}

// start runs the unit and a holder that hears its news. The upkeep is done every second, and the
// administrator may manage everything of K10.
func start(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t}
	carrier := eventstest.Start(t, made.Installation,
		transport.Unit{Workload: "k18-secrets", Publishes: api.Events},
		transport.Unit{Workload: holder, Follows: []transport.Follow{changes}})
	made.settings = storetest.Settings(t, made.Installation)
	maps.Copy(made.settings, carrier.Settings())
	made.settings["UPKEEP_INTERVAL"] = "1s"
	if _, err := unittest.Run(t, made.Installation, holder, carrier.Settings(), made.listen); err != nil {
		t.Fatal(err)
	}
	made.allow(holder)
	made.run()
	return made
}

// run starts the unit over the same database, instead of the one before.
func (s *stage) run() {
	s.t.Helper()
	if s.unit != nil {
		if err := s.unit.Stop(); err != nil {
			s.t.Fatal(err)
		}
	}
	s.unit = s.Start(component(), s.settings)
	s.unit.Address()
}

// listen connects the holder.
func (s *stage) listen(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	return bus.Follow(changes.Provider, changes.Subject, func(_ context.Context, event events.Event) error {
		var news secrets.News
		if err := event.Decode(&news); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.heard = append(s.heard, news)
		return nil
	})
}

// hear waits until the holder has heard exactly some news, each in short, e.g. "rotated 2".
func (s *stage) hear(expected ...string) []secrets.News {
	s.t.Helper()
	var heard []secrets.News
	s.eventually(fmt.Sprintf("the news %q", expected), func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		heard = slices.Clone(s.heard)
		var said []string
		for _, news := range heard {
			said = append(said, fmt.Sprintf("%s %d", news.Change, news.Version))
		}
		return slices.Equal(said, expected)
	})
	return heard
}

// eventually waits until something is the case.
func (s *stage) eventually(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not there: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// allow lets the administrator manage the secrets of some owners.
func (s *stage) allow(owners ...string) {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		owner, _, _ := strings.Cut(asked.Resource.ID, "/")
		return asked.Subject == administrator && asked.Action == "secret.manage" && asked.Resource.Type == "Secret" &&
			asked.Resource.Attributes["owner"] == owner && slices.Contains(owners, owner)
	})
}

// call calls an operation of the unit, ready or not, and returns the code of a refusal.
func (s *stage) call(calls *client.Client, call callctx.Call, operation string, input client.Input, answer any) string {
	s.t.Helper()
	ctx, end := callctx.With(s.t.Context(), call)
	defer end()
	_, err := calls.Call(ctx, operation, input, answer)
	if err == nil {
		return ""
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatalf("%s: %v", operation, err)
	}
	return received.Code
}

// provider is the unit for its callers.
func (s *stage) provider() client.Provider {
	address := "https://" + s.unit.Log.Attribute(s.t, "ready", "address")
	return client.Provider{Workload: "k18-secrets", Address: address, Contract: api.Secrets}
}

// read lets a workload read a version of a secret, or the current one for zero.
func (s *stage) read(workload string, secret secrets.Secret, number int) (secrets.Value, string) {
	s.t.Helper()
	input := client.Input{Path: pathOf(secret)}
	if number != 0 {
		input.Body = map[string]any{"version": number}
	}
	var value secrets.Value
	calls := s.Client(workload, s.provider(), nil)
	code := s.call(calls, callctx.NewCall("system.secret-read"), "readSecretValue", input, &value)
	return value, code
}

// manage lets a person call an operation through K01.
func (s *stage) manage(token callctx.Token, operation string, input client.Input, answer any) string {
	s.t.Helper()
	call := callctx.NewCall("operations")
	call.Token = &token
	return s.call(s.Client("k01", s.provider(), s.Issuer.Session(token)), call, operation, input, answer)
}

// put lets the administrator store a value and fails the test when that does not succeed.
func (s *stage) put(secret secrets.Secret, value string, more map[string]any) secrets.Meta {
	s.t.Helper()
	var made secrets.Meta
	if code := s.manage(by(administrator), "putSecretVersion", newValue(secret, value, more), &made); code != "" {
		s.t.Fatal(code)
	}
	return made
}

// entries returns what the evidence chain has about secrets.
func (s *stage) entries() []secrets.Entry {
	s.t.Helper()
	var found []secrets.Entry
	for _, stored := range s.Chain.Entries("k18.secret") {
		var entry secrets.Entry
		if err := json.Unmarshal(stored.Fields, &entry); err != nil {
			s.t.Fatal(err)
		}
		found = append(found, entry)
	}
	return found
}

// by returns the token of a person who has just signed in.
func by(person wire.Pseudonym) callctx.Token { return callctx.Token{Subject: person} }

// pathOf leads to a secret.
func pathOf(secret secrets.Secret) map[string]string {
	return map[string]string{"owner": secret.Owner, "name": secret.Name}
}

// newValue is the request that stores a value.
func newValue(secret secrets.Secret, value string, more map[string]any) client.Input {
	body := map[string]any{"kind": "other", "value": value, "reason": because}
	maps.Copy(body, more)
	return client.Input{Path: pathOf(secret), Body: body}
}

// settingsOf returns the settings of a unit without an event transport, which must not stop it.
func settingsOf(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	maps.Copy(settings, storetest.Settings(t, installation))
	return settings
}
