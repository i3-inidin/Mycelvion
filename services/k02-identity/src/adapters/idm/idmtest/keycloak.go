// A real Keycloak as the customer's IDM. It is set up the way K02 asks of every IDM (K02 LLD part 4, 2).

package idmtest

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json/v2"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
)

const (
	keycloakImage = "quay.io/keycloak/keycloak:26.8.4" +
		"@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165"
	// startWait is how long Keycloak may take until it answers.
	startWait = 3 * time.Minute
	// realmPath leads to the realm of realm.json, groupAttribute has the identifier of a group there.
	realmPath      = "/realms/customer"
	groupAttribute = "group-id"
)

// realm is what Keycloak knows from the start: a realm with groups, each with an identifier.
//
//go:embed realm.json
var realm []byte

// Keycloak is a running Keycloak with one realm. In front of it stands a proxy with a certificate that
// K02 accepts, as in an installation, because Keycloak itself cannot use one.
type Keycloak struct {
	*Site
	// Issuer is the issuer of the realm.
	Issuer string

	t        *testing.T
	password string
	client   *http.Client
}

// StartKeycloak runs Keycloak until the test ends.
func StartKeycloak(t *testing.T) *Keycloak {
	t.Helper()
	site := newSite(t)
	made := &Keycloak{
		Site: site, Issuer: site.Address + realmPath, t: t, password: rand.Text(),
		client: &http.Client{Transport: sites(site.Way()), Timeout: time.Minute},
	}
	container, err := containertest.Run(containertest.Program{
		Image: keycloakImage, Port: 8080,
		Options: []string{
			"--env", "KC_HOSTNAME=" + made.Address, "--env", "KC_PROXY_HEADERS=xforwarded",
			"--env", "KC_BOOTSTRAP_ADMIN_USERNAME=admin", "--env", "KC_BOOTSTRAP_ADMIN_PASSWORD=" + made.password,
		},
		Arguments: []string{"start-dev"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(container.Log())
		}
		if err := container.Remove(); err != nil {
			t.Error(err)
		}
	})
	behind := &url.URL{Scheme: "http", Host: container.Address}
	site.serve(&httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(behind)
			request.Out.Host = request.In.Host
			request.SetXForwarded()
		},
		// Until Keycloak listens, every request of await would be reported here.
		ErrorLog: log.New(io.Discard, "", 0),
	})
	made.await()
	made.administer(http.MethodPost, "", realm)
	return made
}

// Register makes K02 a client of the realm.
func (k *Keycloak) Register(client Client) {
	k.t.Helper()
	keys, err := json.Marshal(client.Keys)
	if err != nil {
		k.t.Fatal(err)
	}
	k.administer(http.MethodPost, "/customer/clients", map[string]any{
		"clientId": client.ID, "redirectUris": client.Redirects, "clientAuthenticatorType": "client-jwt",
		"serviceAccountsEnabled": true, "fullScopeAllowed": false,
		"attributes": map[string]string{
			"use.jwks.string": "true", "jwks.string": string(keys),
			"token.endpoint.auth.signing.alg": "ES256", "pkce.code.challenge.method": "S256",
		},
		// Keycloak's own claim for groups has names, which can change. This one has the attribute of
		// every group of the person and of all groups above it.
		"protocolMappers": []any{map[string]any{
			"name": "groups", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
			"config": map[string]string{
				"user.attribute": groupAttribute, "aggregate.attrs": "true", "multivalued": "true",
				"claim.name": "groups", "jsonType.label": "String", "id.token.claim": "true",
			},
		}, map[string]any{
			// Keycloak's directory takes only tokens that are for it.
			"name": "directory", "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
			"config": map[string]string{"included.custom.audience": k.Directory(), "access.token.claim": "true"},
		}},
	})
}

// Hire gives somebody an account and returns their password. The subject is Keycloak's choice.
func (k *Keycloak) Hire(person Person) string {
	k.t.Helper()
	password := rand.Text()
	first, last, _ := strings.Cut(person.Display, " ")
	k.administer(http.MethodPost, "/customer/users", map[string]any{
		"username": person.User, "email": person.Email, "emailVerified": true, "enabled": true,
		"firstName": first, "lastName": last, "groups": person.Groups,
		"credentials": []any{map[string]any{"type": "password", "value": password, "temporary": false}},
	})
	return password
}

// await returns when Keycloak answers.
func (k *Keycloak) await() {
	k.t.Helper()
	for end := time.Now().Add(startWait); ; time.Sleep(time.Second) {
		response, err := k.client.Get(k.Address + "/realms/master")
		if err != nil {
			k.t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode == http.StatusOK {
			return
		}
		if time.Now().After(end) {
			k.t.Fatalf("Keycloak does not answer, status %d", response.StatusCode)
		}
	}
}

// administer uses Keycloak's interface for administrators and returns the answer. Content is JSON or
// becomes it.
func (k *Keycloak) administer(method, path string, content any) []byte {
	k.t.Helper()
	text, isText := content.([]byte)
	if !isText && content != nil {
		var err error
		if text, err = json.Marshal(content); err != nil {
			k.t.Fatal(err)
		}
	}
	request, err := http.NewRequest(method, k.Address+"/admin/realms"+path, bytes.NewReader(text))
	if err != nil {
		k.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+k.administrator())
	status, answer := k.ask(k.client.Do(request))
	if status < http.StatusOK || status > http.StatusNoContent {
		k.t.Fatalf("Keycloak answers %d to %s %s: %s", status, method, path, answer)
	}
	return answer
}

// administrator returns a token for the interface for administrators.
func (k *Keycloak) administrator() string {
	k.t.Helper()
	status, answer := k.ask(k.client.PostForm(k.Address+"/realms/master/protocol/openid-connect/token", url.Values{
		"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {"admin"}, "password": {k.password},
	}))
	var read struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(answer, &read); err != nil || status != http.StatusOK {
		k.t.Fatalf("Keycloak gives its administrator no token, status %d, %v", status, err)
	}
	return read.Token
}

// ask returns status and content of an answer.
func (k *Keycloak) ask(response *http.Response, err error) (int, []byte) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(response.Body)
	if err != nil {
		k.t.Fatal(err)
	}
	return response.StatusCode, answer
}
