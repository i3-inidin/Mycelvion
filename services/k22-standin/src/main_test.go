// Tests of the running stand-in with components that enrol, renew and get revoked over the network
// (K22 LLD 10). They are also the tests of the HTTP client in libs/go-identity.

package main

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// standin is a running stand-in with its directories.
type standin struct {
	t               *testing.T
	address, folder string
}

// settingsOf returns the settings of a stand-in that uses a folder.
func settingsOf(folder, profile string) *config.Reader {
	values := map[string]string{
		"INSTALLATION": "test", "PROFILE": profile, "LISTEN": "127.0.0.1:0", "HEALTH_LISTEN": "127.0.0.1:0",
		"AUTHORITY_DIR": filepath.Join(folder, "authority"), "CREDENTIAL_DIR": filepath.Join(folder, "credentials"),
		"COMPONENTS": "k13, k14,k18,k20:2",
	}
	return config.New("k22", func(name string) (string, bool) {
		value, found := values[strings.TrimPrefix(name, "MYCELVION_K22_")]
		return value, found
	})
}

// start runs a stand-in on the state in a folder until the returned function is called.
func start(t *testing.T, folder string) (*standin, func()) {
	t.Helper()
	log := servicetest.NewLog()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- unit.Run(ctx, component(), settingsOf(folder, "development"), slog.New(log)) }()
	stop := func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("stand-in: %v", err)
		}
	}
	return &standin{t: t, address: "https://" + log.Attribute(t, "ready", "address"), folder: folder}, stop
}

// enrolment returns what the stand-in handed out for a component.
func (s *standin) enrolment(component string) identity.Enrolment {
	s.t.Helper()
	return s.enrolmentIn(component, component)
}

// enrolmentIn returns what the stand-in put into a place for a component.
func (s *standin) enrolmentIn(place, component string) identity.Enrolment {
	s.t.Helper()
	directory := filepath.Join(s.folder, "credentials", place)
	secret, err := fs.ReadFile(os.DirFS(directory), "credential")
	if err != nil {
		s.t.Fatal(err)
	}
	text, err := fs.ReadFile(os.DirFS(directory), "bundle-key.pem")
	if err != nil {
		s.t.Fatal(err)
	}
	key, err := unit.ParseBundleKey(text)
	if err != nil {
		s.t.Fatal(err)
	}
	name, err := identity.NewName("test", component)
	if err != nil {
		s.t.Fatal(err)
	}
	return identity.Enrolment{Name: name, Address: s.address, Credential: string(secret), BundleKey: key}
}

// enrol gives a component its first certificate.
func (s *standin) enrol(component string) *identity.Identity {
	s.t.Helper()
	own, err := identity.Enrol(s.t.Context(), s.enrolment(component))
	if err != nil {
		s.t.Fatal(err)
	}
	return own
}

// post sends a request as a component and returns the status and the error code.
func (s *standin) post(own *identity.Identity, path string, body any) (int, string) {
	s.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}
	transport := own.Transport("k22")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Post(
		s.address+"/v1/tenants/test/"+path, "application/json", strings.NewReader(string(encoded)))
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	var refusal struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(content, &refusal); err != nil {
		s.t.Fatal(err)
	}
	return response.StatusCode, refusal.Code
}

// requestFor creates a certificate request for a component with a key.
func requestFor(t *testing.T, component string, key *mldsa.PrivateKey) string {
	t.Helper()
	name, err := identity.NewName("test", component)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.CertificateRequest{URIs: []*url.URL{name.URI()}}
	der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
}

func newKey(t *testing.T) *mldsa.PrivateKey {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestComponentEnrolsAndRenews(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	own := running.enrol("k13")
	first := own.Certificate()
	if name, err := identity.NameOf(first); err != nil || name.Component != "k13" {
		t.Fatalf("certificate for %q, %v", name, err)
	}
	if err := own.Renew(t.Context()); err != nil {
		t.Fatal(err)
	}
	if own.Certificate().SerialNumber.Cmp(first.SerialNumber) == 0 {
		t.Error("the renewal gave the same certificate")
	}
}

func TestCredentialIsValidOnce(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	running.enrol("k13")
	if _, err := identity.Enrol(t.Context(), running.enrolment("k13")); !errors.Is(err, identity.ErrAuthority) {
		t.Errorf("second use of a credential: %v", err)
	}
	stolen := running.enrolment("k14")
	stolen.Name.Component = "k18"
	if _, err := identity.Enrol(t.Context(), stolen); !errors.Is(err, identity.ErrAuthority) {
		t.Errorf("credential of k14 for k18: %v", err)
	}
	running.enrol("k14")
}

func TestInstancesHaveTheSameNameAndTheirOwnCertificates(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	var serials []string
	for _, place := range []string{"k20-1", "k20-2"} {
		own, err := identity.Enrol(t.Context(), running.enrolmentIn(place, "k20"))
		if err != nil {
			t.Fatalf("%s: %v", place, err)
		}
		if name, err := identity.NameOf(own.Certificate()); err != nil || name.Component != "k20" {
			t.Errorf("%s got a certificate for %q, %v", place, name, err)
		}
		serials = append(serials, own.Certificate().SerialNumber.String())
	}
	if serials[0] == serials[1] {
		t.Error("two instances have the same certificate")
	}
}

func TestRenewalIsForTheOwnNameWithANewKey(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	own, key := running.enrol("k13"), newKey(t)
	renewal := func(request string) map[string]string {
		return map[string]string{"profile": identity.Profile, "csr": request}
	}
	status, code := running.post(own, "certificates", renewal(requestFor(t, "k14", newKey(t))))
	if status != http.StatusUnprocessableEntity || code != "PROFILE_MISMATCH" {
		t.Errorf("another name: %d %s", status, code)
	}
	if status, _ = running.post(own, "certificates", renewal(requestFor(t, "k13", key))); status != http.StatusCreated {
		t.Errorf("own name: %d", status)
	}
	status, code = running.post(own, "certificates", renewal(requestFor(t, "k13", key)))
	if status != http.StatusUnprocessableEntity || code != "KEY_REUSED" {
		t.Errorf("same key: %d %s", status, code)
	}
	if status, code = running.post(own, "certificates", renewal("nothing")); code != "REQUEST_INVALID" {
		t.Errorf("no request: %d %s", status, code)
	}
	if status, code = running.post(own, "certificates", map[string]string{"csr": "x"}); code != "REQUEST_INVALID" {
		t.Errorf("no profile: %d %s", status, code)
	}
}

func TestOnlyTheKillSwitchRevokes(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	victim, killSwitch := running.enrol("k13"), running.enrol("k14")
	path := fmt.Sprintf("certificates/development/%s/revoke", victim.Certificate().SerialNumber.Text(16))
	reason := map[string]string{"reason": "privilegeWithdrawn"}
	if status, code := running.post(running.enrol("k18"), path, reason); status != http.StatusForbidden {
		t.Errorf("k18 revokes: %d %s", status, code)
	}
	if status, code := running.post(killSwitch, path, reason); status != http.StatusOK {
		t.Errorf("k14 revokes: %d %s", status, code)
	}
	unknown := "certificates/development/abc/revoke"
	if status, code := running.post(killSwitch, unknown, reason); status != http.StatusNotFound {
		t.Errorf("unknown certificate: %d %s", status, code)
	}
	if err := victim.Renew(t.Context()); err == nil {
		t.Error("a revoked component renews its certificate")
	}
}

func TestRestartKeepsAuthorityAndIdentities(t *testing.T) {
	folder := t.TempDir()
	running, stop := start(t, folder)
	kept := running.enrolment("k13")
	kept.State = filepath.Join(folder, "identity.pem")
	first, err := identity.Enrol(t.Context(), kept)
	if err != nil {
		t.Fatal(err)
	}
	stop()

	running, stop = start(t, folder)
	defer stop()
	kept.Address = running.address
	again, err := identity.Enrol(t.Context(), kept)
	if err != nil {
		t.Fatalf("a restarted component cannot go on with its certificate: %v", err)
	}
	if again.Certificate().SerialNumber.Cmp(first.Certificate().SerialNumber) != 0 {
		t.Error("the restarted component has another certificate")
	}
	if err := again.Renew(t.Context()); err != nil {
		t.Errorf("renewal after the restart: %v", err)
	}
	if fresh := running.enrolment("k13"); fresh.Credential == kept.Credential {
		t.Error("the used credential was not replaced")
	}
}

func TestStandinRefusesEveryOtherProfile(t *testing.T) {
	for _, profile := range []string{"standard", "small", "Development", ""} {
		settings := settingsOf(t.TempDir(), profile)
		if err := unit.Run(t.Context(), component(), settings, slog.New(slog.DiscardHandler)); err == nil {
			t.Errorf("the stand-in starts with profile %q", profile)
		}
	}
}

func TestAnotherInstallationIsNotFound(t *testing.T) {
	running, stop := start(t, t.TempDir())
	defer stop()
	other := running.enrolment("k13")
	other.Name.Installation = "other"
	if _, err := identity.Enrol(t.Context(), other); !errors.Is(err, identity.ErrAuthority) {
		t.Errorf("enrolment for another installation: %v", err)
	}
}
