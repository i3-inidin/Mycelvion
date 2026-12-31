// Tests of what the operator decides for the adapter (contract k10.configuration.v1).

package config

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// certified returns a new certificate that signs itself, either of an authority or of somebody else.
func certified(t *testing.T, authority bool) string {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "Somebody"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		BasicConstraintsValid: true, IsCA: authority,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.PublicKey(), private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestTheHostsOfTheOperator(t *testing.T) {
	naming := func(anchor string, hosts ...string) string {
		var providers []map[string]string
		for _, host := range hosts {
			providers = append(providers, map[string]string{"host": host, "trust_anchor": anchor})
		}
		text, err := json.Marshal(map[string]any{"providers": providers})
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	const placeholder = "-----BEGIN CERTIFICATE-----\nof somebody\n-----END CERTIFICATE-----\n"
	anchor := certified(t, true)
	for _, test := range []struct {
		name, document string
		// expected are the hosts, or after an ! what the message has to name.
		expected string
	}{
		{"no provider", `{}`, ""},
		{"two hosts", naming(anchor, "models.example.org:443", "api.example.org:8443"),
			"api.example.org:8443 models.example.org"},
		{"several anchors", naming(anchor+certified(t, true), "models.example.org"), "models.example.org"},
		{"a pattern", naming(anchor, "*.example.org"), "!"},
		{"an address", naming(anchor, "https://models.example.org"), "!"},
		{"no anchor", `{"providers":[{"host":"models.example.org"}]}`, "!"},
		{"an unknown part", `{"hosts":[]}`, "!"},
		{"a host twice", naming(anchor, "models.example.org", "models.example.org:443"),
			"!models.example.org is there twice"},
		{"no certificate", naming(placeholder, "models.example.org"), "!trust anchor of models.example.org"},
		{"something after it", naming(anchor+"and more", "models.example.org"), "!not a certificate"},
		{"no authority", naming(certified(t, false), "models.example.org"), "!Somebody"},
	} {
		hosts, err := parse([]byte(test.document))
		if fault, refused := strings.CutPrefix(test.expected, "!"); refused {
			if err == nil || !strings.Contains(err.Error(), fault) {
				t.Errorf("%s: %v", test.name, err)
			}
			continue
		}
		if got := strings.Join(slices.Sorted(maps.Keys(hosts)), " "); err != nil || got != test.expected {
			t.Errorf("%s: %q, %v", test.name, got, err)
		}
	}
}
