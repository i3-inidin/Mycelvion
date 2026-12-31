// The stage of the tests: the running unit with a real database. The components it asks are stand-ins.

package main

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	// patience bounds how long something may take that happens beside a call.
	patience = 20 * time.Second
)

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	settings map[string]string
	unit     *trusttest.Unit
	database *store.Store

	knowledge *standin.Knowledge
	models    *standin.Models
	memory    *standin.Experience
	privacy   *standin.Privacy
}

// start runs the unit with an empty database. Tests run side by side, except those that stop the database server or
// in which a part has only a few seconds for its work.
func start(t *testing.T) *stage {
	t.Helper()
	return startWith(t, nil)
}

// startWith is start with settings that differ from the usual ones.
func startWith(t *testing.T, settings map[string]string) *stage {
	t.Helper()
	made := prepare(t)
	maps.Copy(made.settings, settings)
	made.open()
	return made
}

// prepare returns the stage with everything around the unit. The unit does not run yet.
func prepare(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t}
	made.knowledge = standin.StartKnowledge(t, made.Kernel)
	made.models = standin.StartModels(t, made.Kernel)
	made.memory = standin.StartExperience(t, made.Kernel)
	made.privacy = standin.StartPrivacy(t, made.Kernel)
	made.settings = storetest.Settings(t, made.Installation)
	maps.Copy(made.settings, map[string]string{
		"EVENTS_ADDRESS": "127.0.0.1:1", "K09_ADDRESS": made.knowledge.Address, "K10_ADDRESS": made.models.Address,
		"K12_ADDRESS": made.memory.Address, "K17_ADDRESS": made.privacy.Address,
	})
	return made
}

// open runs the unit with an empty database, and opens the database for the test as well.
func (s *stage) open() {
	s.t.Helper()
	s.run()
	steps, err := postgres.Migrations()
	if err != nil {
		s.t.Fatal(err)
	}
	s.database, err = storetest.OpenWith(s.t, s.Installation, s.settings, steps, privacy.Tables())
	if err != nil {
		s.t.Fatal(err)
	}
}

// run starts the unit, for a second time after its end.
func (s *stage) run() {
	s.t.Helper()
	s.unit = s.Start(component(), s.settings)
	s.unit.Address()
}

// restart ends the unit, changes the database, and starts the unit again.
func (s *stage) restart(statements ...string) {
	s.t.Helper()
	if err := s.unit.Stop(); err != nil {
		s.t.Fatal(err)
	}
	for _, statement := range statements {
		s.execute(statement)
	}
	s.run()
}

// hurry starts the unit again with short pauses between the rounds that delete what is due.
func (s *stage) hurry() {
	s.t.Helper()
	s.settings["DELETION_PAUSE"] = "100ms"
	s.restart()
}

// as returns a client of the unit for K01 on behalf of somebody.
func (s *stage) as(claims callctx.Token) *client.Client {
	provider := client.Provider{Workload: "k05", Address: s.unit.Address(), Contract: api.Assistant}
	return s.Client("k01", provider, s.Issuer.Session(claims))
}

// call sends a request for a person. It returns the status of the answer, and the code with which the
// unit refuses the request.
func (s *stage) call(person wire.Pseudonym, operation string, input client.Input, answer any) (int, string) {
	s.t.Helper()
	return s.send(s.as(callctx.Token{Subject: person}), operation, input, answer)
}

// send is call with a client of the test.
func (s *stage) send(calls *client.Client, operation string, input client.Input, answer any) (int, string) {
	s.t.Helper()
	output, err := calls.Call(servicetest.Run(s.t), operation, input, answer)
	if received, answered := client.Received(err); answered {
		return received.Status, strings.TrimPrefix(received.Code, "k05.")
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return output.Status, ""
}

// execute changes the database beside the unit.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// count returns a number from the database.
func (s *stage) count(statement string, arguments ...any) (found int) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// notice returns the notices of the unit about one of its parts.
func (s *stage) notice(part string) error {
	s.t.Helper()
	for _, notice := range s.unit.Report().Notices {
		if strings.HasPrefix(notice, part) {
			return errors.New(notice)
		}
	}
	return nil
}
