// Tests of what cannot change under an admission of K04 (K10 LLD 5.1).

package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

const needsNewEntry = "k10.conflict.needs_new_entry"

func TestAnAdmittedProviderStaysWhatItIs(t *testing.T) {
	stage := start(t)
	stage.stock()
	company, server := provider("example"), house()
	known := len(stage.Chain.Entries("k10.catalogue"))
	for _, step := range []struct {
		name   string
		of     catalogue.Provider
		change func(*catalogue.Provider)
	}{
		{"another host", company, func(p *catalogue.Provider) { p.Endpoint = "https://elsewhere.example.org/v1" }},
		{"another path", company, func(p *catalogue.Provider) { p.Endpoint += "/other" }},
		{"another family", company, func(p *catalogue.Provider) { p.Family = "mistral" }},
		{"another location", company, func(p *catalogue.Provider) { p.Location = "other" }},
		{"a server of the installation instead", company, func(p *catalogue.Provider) {
			p.Program, p.Location = "k10-vllm", "local"
		}},
		{"another server of the installation", server, func(p *catalogue.Provider) { p.Program = "k10-other" }},
		{"a host outside that is still called local", server, func(p *catalogue.Provider) {
			p.Program, p.Endpoint = "", "https://elsewhere.example.org/v1"
		}},
		{"another host while it is withdrawn", company, func(p *catalogue.Provider) {
			p.Endpoint, p.State = "https://elsewhere.example.org/v1", catalogue.Withdrawn
		}},
	} {
		next := step.of
		step.change(&next)
		if code := stage.changes(next, 1); code != needsNewEntry {
			t.Errorf("%s: %q", step.name, code)
		}
	}
	if now := len(stage.Chain.Entries("k10.catalogue")); now != known {
		t.Errorf("%d refused changes are in the evidence chain as changes", now-known)
	}
	company.CredentialRef, company.EgressHosts = "secret/k10-adapter/next", []string{"example.example.com"}
	if code := stage.changes(company, 1); code != "" {
		t.Errorf("another credential: %q", code)
	}
}

// The key of one host never goes to another, also not that of a provider out of use.
func TestACredentialBelongsToOneProvider(t *testing.T) {
	stage := start(t)
	k01 := stage.as("k01", administrator)
	first, second := provider("first"), provider("second")
	first.CredentialRef = "secret/k10-adapter/first"
	k01.add([]catalogue.Provider{first, second}, nil)
	first.State = catalogue.Withdrawn
	if code := stage.changes(first, 1); code != "" {
		t.Fatal(code)
	}
	second.CredentialRef = first.CredentialRef
	if code := stage.changes(second, 1); code != "k10.invalid.request" {
		t.Errorf("a change to the credential of another provider: %q", code)
	}
	third := provider("third")
	third.CredentialRef = first.CredentialRef
	_, code := k01.call("addProvider", client.Input{Header: fresh(), Body: third}, nil)
	if code != "k10.invalid.request" {
		t.Errorf("a new provider with the credential of another one: %q", code)
	}
	first.State = catalogue.Available
	if code := stage.changes(first, 2); code != "" {
		t.Errorf("its own credential: %q", code)
	}
}

func TestAnAdmittedModelStaysWhatItIs(t *testing.T) {
	stage := start(t)
	stage.stock()
	k01 := stage.as("k01", administrator)
	change := func(next catalogue.Model) string {
		_, code := k01.call("changeModel", client.Input{
			Path: map[string]string{"model": next.ID}, Header: based(1), Body: next,
		}, nil)
		return code
	}
	for name, replace := range map[string]func(*catalogue.Model){
		"another provider":             func(m *catalogue.Model) { m.Provider = "house" },
		"another name at the provider": func(m *catalogue.Model) { m.ProviderModel = "larger" },
		"another version":              func(m *catalogue.Model) { m.Version = "2027-01" },
	} {
		next := model("large", "example")
		if replace(&next); change(next) != needsNewEntry {
			t.Errorf("%s is taken", name)
		}
	}
	narrower := model("large", "example")
	narrower.DataClasses = []string{"internal"}
	if code := change(narrower); code != "" {
		t.Errorf("fewer data classes: %q", code)
	}
}

// From the day on which a provider has another address until K04 has admitted its models, nothing goes there.
func TestAnotherAddressWaitsForItsAdmission(t *testing.T) {
	stage := start(t)
	stage.stock()
	expect := func(when, class string, names ...string) {
		t.Helper()
		if got, code := stage.usable("answer", class); code != "" || !slices.Equal(got, names) {
			t.Errorf("%s: %v (%s), expected %v", when, got, code, names)
		}
	}
	elsewhere, sold := provider("elsewhere"), provider("example")
	stage.as("k01", administrator).add(
		[]catalogue.Provider{elsewhere}, []catalogue.Model{model("large-elsewhere", "elsewhere")})
	expect("before the admission", "confidential", "large eu", "small eu")
	sold.State = catalogue.Withdrawn
	if code := stage.changes(sold, 1); code != "" {
		t.Fatal(code)
	}
	expect("in between", "internal", "home local")
	expect("in between", "confidential")

	stage.registry.admit("large-elsewhere", "internal")
	stage.unit.Log.Attribute(t, "event transport connected", "")
	stage.revoked("large-elsewhere") // the event says only that there is something new
	admitted := func() bool {
		got, _ := stage.usable("answer", "internal")
		return slices.Equal(got, []string{"home local", "large-elsewhere eu"})
	}
	for deadline := time.Now().Add(patience); !admitted(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the new address is not used after its admission")
		}
	}
	expect("with a narrower admission", "confidential")
}

// An entry from before that calls a host outside a part of the installation gets no text, and somebody learns of it.
func TestAnOldEntryThatIsOnlyCalledLocalGetsNoCall(t *testing.T) {
	stage := start(t)
	stage.stock()
	err := stage.database().Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE provider SET entry = entry - 'program' WHERE id = 'house'")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	named := func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "providers") && strings.Contains(notice, "house")
		})
	}
	if names, code := stage.usable("answer", "restricted"); code != "" || len(names) != 0 {
		t.Errorf("usable are %v (%s)", names, code)
	}
	if !named() {
		t.Errorf("the health report has %q", stage.unit.Report().Notices)
	}
	old := house()
	old.Program = ""
	if code := stage.changes(old, 1); code != "k10.invalid.request" {
		t.Errorf("such an entry is taken: %q", code)
	}
	old.State = catalogue.Withdrawn
	if code := stage.changes(old, 1); code != "" {
		t.Errorf("such an entry cannot be withdrawn: %q", code)
	}
	if names, code := stage.usable("answer", "internal"); code != "" || len(names) != 2 || named() {
		t.Errorf("usable are %v (%s), and the notice stays: %v", names, code, named())
	}
}

// changes sends the next state of a provider as an administrator does, and returns why it was refused.
func (s *stage) changes(next catalogue.Provider, revision int) string {
	s.t.Helper()
	_, code := s.as("k01", administrator).call("changeProvider", client.Input{
		Path: map[string]string{"provider": next.ID}, Header: based(revision), Body: next,
	}, nil)
	return code
}
