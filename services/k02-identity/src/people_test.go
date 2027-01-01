// Tests of the directory with its database, the evidence chain and the events (K02 LLD 7.2 and 9).

package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// codeOf returns the code of a problem without the component.
func codeOf(err error) string {
	found, isProblem := problem.As(err)
	if !isProblem {
		return fmt.Sprint(err)
	}
	return strings.TrimPrefix(found.Code, "k02.")
}

func TestANewPersonIsProvenThenAnnounced(t *testing.T) {
	stage := start(t)
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	person, err := stage.directory.Observe(ctx, ada(true, "g-works", "other"))
	if err != nil {
		t.Fatal(err)
	}
	stage.expect("k02.person.provisioned")
	entry := stage.Chain.Only(t, "k02.person")
	if entry.Principal != person.Pseudonym || entry.Run != call.Run || entry.Purpose != call.Purpose {
		t.Errorf("entry about %s in run %s for %s", entry.Principal, entry.Run, entry.Purpose)
	}
	if text := string(entry.Fields); text != `{"change":"provisioned","source":"scim"}` {
		t.Errorf("fields %s", text)
	}
	data := stage.heard.data(t, "k02.person.provisioned")
	proof, _ := data["evidence"].(map[string]any)
	if data["person"] != string(person.Pseudonym) || fmt.Sprint(data["areas"]) != "[works]" || proof["hash"] == "" {
		t.Errorf("event %v", data)
	}
	if again := stage.observe(ada(true, "other", "g-works")); again.Version != person.Version {
		t.Error("the same observation changed the person")
	}
}

func TestTheDatabaseDoesNotSayWhoSomebodyIs(t *testing.T) {
	stage := start(t)
	stage.observe(ada(true))
	var content string
	err := stage.inside().Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT string_agg(row_to_json(t)::text, '') FROM person t").Scan(&content)
	})
	if err != nil || !strings.Contains(content, issuer) {
		t.Fatalf("table %q, %v", content, err)
	}
	for _, name := range []string{"Ada Example", "ada@example.org"} {
		if strings.Contains(content, name) || strings.Contains(content, fmt.Sprintf("%x", name)) {
			t.Errorf("the table contains %q", name)
		}
	}
}

func TestSomebodyWhoLeavesIsCutOff(t *testing.T) {
	stage := start(t)
	before := time.Now()
	person := stage.observe(ada(true, "g-works"))
	gone, err := stage.directory.Remove(servicetest.Run(t), person.Subject, directory.SCIM)
	if err != nil {
		t.Fatal(err)
	}
	if gone.State != directory.Deprovisioned || gone.RevokedBefore.Before(before) {
		t.Errorf("state %s, cut off before %s", gone.State, gone.RevokedBefore)
	}
	cut, err := stage.revocations.RevokedBefore(t.Context(), "principal", string(person.Pseudonym))
	if err != nil || !cut.Equal(gone.RevokedBefore) {
		t.Errorf("cut-off %s, %v", cut, err)
	}
	stage.expect("k02.person.provisioned", "k02.person.deprovisioned", "k02.revocation")
	if data := stage.heard.data(t, "k02.revocation"); data["id"] != string(person.Pseudonym) ||
		data["revoked_before"] != wire.At(cut).String() {
		t.Errorf("event %v", data)
	}
	if entries := stage.Chain.Entries("k02.person"); len(entries) != 2 {
		t.Errorf("%d entries", len(entries))
	}
}

// An entry that has waited while K02 was updated is still of the older version of its type.
func TestAnEntryThatWaitsKeepsItsVersion(t *testing.T) {
	kind, _ := evidence.Types.EvidenceType("k02.person")
	for name, test := range map[string]struct {
		waits    string
		expected int
	}{
		"of an older release":               {`{"version":7,`, 7},
		"from before K02 kept the versions": {"{", kind.Version},
	} {
		t.Run(name, func(t *testing.T) {
			stage := start(t)
			stage.Chain.Accept("k02.person", 7)
			stage.Chain.Fail("halted.provider")
			stage.observe(ada(true, "g-works"))
			execute(t, stage.inside(), `UPDATE outbox SET content = convert_to(regexp_replace(
  convert_from(content, 'UTF8'), '^\{"version":[0-9]+,', $1), 'UTF8') WHERE kind = 'entry'`, test.waits)
			stage.Chain.Fail("")
			stage.expect("k02.person.provisioned")
			if entry := stage.Chain.Only(t, "k02.person"); entry.Version != test.expected {
				t.Errorf("sent with the version %d", entry.Version)
			}
		})
	}
}

func TestOnePersonComesInOnlyOnce(t *testing.T) {
	stage := start(t)
	var all sync.WaitGroup
	var found sync.Map
	for range 8 {
		all.Go(func() {
			person, err := stage.directory.Observe(servicetest.Run(t), ada(true, "g-works"))
			if err != nil {
				t.Error(err)
				return
			}
			found.Store(person.Pseudonym, true)
		})
	}
	all.Wait()
	found.Range(func(pseudonym, _ any) bool {
		if first, err := stage.people.Find(t.Context(), ada(true).Subject); err != nil || first.Pseudonym != pseudonym {
			t.Errorf("%v is another person than %+v, %v", pseudonym, first, err)
		}
		return true
	})
	stage.expect("k02.person.provisioned")
}

func TestWithoutK13AChangeWorksAtOnceAndIsProvenLater(t *testing.T) {
	stage := start(t)
	person := stage.observe(ada(true, "g-works"))
	stage.expect("k02.person.provisioned")
	stage.Chain.Fail("halted.provider")
	stage.observe(ada(false, "g-works"))
	found, err := stage.people.Get(t.Context(), person.Pseudonym)
	if err != nil || found.State != directory.Suspended || found.RevokedBefore.IsZero() {
		t.Fatalf("person %+v, %v", found, err)
	}
	stage.wait("a notice in the health report", func() bool {
		return strings.Contains(fmt.Sprint(stage.unit.Report()), "evidence of changes")
	})
	if kinds := stage.heard.kinds(); len(kinds) != 1 {
		t.Errorf("announced before the proof: %v", kinds)
	}
	stage.Chain.Fail("")
	stage.expect("k02.person.provisioned", "k02.person.changed", "k02.revocation")
}

func TestWithoutKeysNobodyComesIn(t *testing.T) {
	stage := start(t)
	stage.Vault.Fail("halted.provider")
	if _, err := stage.directory.Observe(servicetest.Run(t), ada(true)); codeOf(err) != "halted.keys" {
		t.Errorf("error %v", err)
	}
	if found, err := stage.people.Find(t.Context(), ada(true).Subject); err != nil || found != nil {
		t.Errorf("person %+v, %v", found, err)
	}
}
