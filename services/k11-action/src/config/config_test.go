// Tests of the configuration of an installation (contract k11.configuration.v1).

package config_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/config"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// example returns the configuration that the README names.
func example(t *testing.T) *installation.Installation {
	t.Helper()
	text, err := os.ReadFile("../../tests/configuration.json")
	if err != nil {
		t.Fatal(err)
	}
	read, err := config.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

func TestTheConfigurationSaysWhatIsConnected(t *testing.T) {
	read := example(t)
	mailbox, known := read.Target("smtp:mailbox/self")
	if !known || !mailbox.Own() || mailbox.Kind != "mailbox" || mailbox.DataClass != "internal" {
		t.Errorf("mailbox %+v, %t", mailbox, known)
	}
	company, known := read.Target("erp:company-01")
	if !known || company.Tool != "erp-payments" || company.Area != "default" || company.Resource != "company-01" {
		t.Errorf("company %+v, %t", company, known)
	}
	if len(read.Domains) != 1 || read.Domains[0] != "example.org" {
		t.Errorf("domains %q", read.Domains)
	}
}

func TestTheConfigurationSaysHowAToolIsReached(t *testing.T) {
	read := example(t)
	gateway, known := read.Tool("mail-gateway")
	if !known || gateway.Adapter != "k11-adapter-smtp" || gateway.Guardian != nil {
		t.Errorf("tool %+v, %t", gateway, known)
	}
	if adapters := read.Adapters(); !slices.Equal(adapters, []string{"k11-adapter-rest", "k11-adapter-smtp"}) {
		t.Errorf("adapters %q", adapters)
	}
	// K20 has the same tool in the example of its own configuration.
	payments, known := read.Tool("erp-payments")
	if !known || payments.Guardian == nil || payments.Guardian.Name != "k20" {
		t.Errorf("tool %+v, %t", payments, known)
	}
}

func TestAConfigurationThatMeansSomethingElseIsRefused(t *testing.T) {
	const relay = `{"id": "mail", "adapter": "k11-adapter-smtp"}`
	cases := map[string]string{
		"no document":            `[]`,
		"an unknown member":      `{"domains": [], "tools": [], "targets": [], "mode": "open"}`,
		"a domain with a prefix": `{"domains": ["@example.org"], "tools": [], "targets": []}`,
		"a unit of another component": `{"domains": [], "targets": [],
			"tools": [{"id": "mail", "adapter": "k07-workflow"}]}`,
		"two tools with a guardian": `{"domains": [], "targets": [], "tools": [
			{"id": "mail", "adapter": "k11-adapter-smtp",
			 "guardian": {"name": "k20", "endpoint": "smtp://k20:8465"}},
			{"id": "erp-payments", "adapter": "k11-adapter-rest",
			 "guardian": {"name": "k20", "endpoint": "https://k20:8444"}}]}`,
		"a guardian whose events have another name": `{"domains": [], "targets": [], "tools": [
			{"id": "mail", "adapter": "k11-adapter-smtp",
			 "guardian": {"name": "k20-smtp", "endpoint": "smtp://k20-smtp:8465"}}]}`,
		"a target of no tool": `{"domains": [], "tools": [` + relay + `], "targets": [
			{"name": "erp:company-01", "tool": "erp-payments", "kind": "erp-payment",
			 "area": "default", "data_class": "public"}]}`,
		"a target of no area": `{"domains": [], "tools": [` + relay + `], "targets": [
			{"name": "smtp:mailbox/invoices", "tool": "mail", "kind": "mailbox", "data_class": "public"}]}`,
	}
	for name, text := range cases {
		if _, err := config.Parse([]byte(text)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

func TestAFaultNamesNoResource(t *testing.T) {
	_, err := config.Parse([]byte(`{"domains": [], "tools": [], "targets": [{"name": "smtp:mailbox/invoices",
		"tool": "mail", "kind": "mailbox", "area": "default", "data_class": "public",
		"resource": "ada@example.org"}]}`))
	if err == nil || strings.Contains(err.Error(), "ada") {
		t.Errorf("%v", err)
	}
}
