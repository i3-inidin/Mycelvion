// What the customer's administrator does with the accounts of people: at the identity provider, and with
// what the identity provider pushes to the platform (contract k02.scim.v1). Keycloak itself does not push,
// so the stand does it in its place.

package outside

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"time"
)

const (
	// pushLife is how long the token is good with which the identity provider pushes.
	pushLife = 30 * 24 * time.Hour

	accountsPlace = "https://" + ProviderHost + "/admin/realms/" + realmName + "/users"
	pushPlace     = "https://" + PlatformHost + "/scim/v2/Users"
	plainType     = "application/json"
	scimType      = "application/scim+json"
	formType      = "application/x-www-form-urlencoded"

	// The administrator of Keycloak itself, whom its realm master knows. A client of the customer's realm
	// would need a scope of Keycloak's own for these calls, and somebody with rights in that realm would be
	// one of the people that the platform reads.
	administratorName = "admin"
	administratorSite = "https://" + ProviderHost + "/realms/master/protocol/openid-connect/token"
	administratorTool = "admin-cli"
)

// secrets are what somebody at the customer proves themselves with. They are new in every run.
type secrets struct {
	// Password is that of the administrator at the identity provider, Push the token of the identity
	// provider at the platform, and Models what the platform shows the provider of models.
	Password string `json:"password"`
	Push     string `json:"push"`
	Models   string `json:"models"`
}

// newSecrets returns secrets that nobody knew before. K02 takes no token to push with that has less than
// 256 bits.
func newSecrets() secrets {
	return secrets{Password: rand.Text(), Push: rand.Text() + rand.Text(), Models: rand.Text()}
}

// environment returns the settings with which Keycloak makes its administrator.
func (s secrets) environment() []byte {
	return fmt.Appendf(nil,
		"KC_BOOTSTRAP_ADMIN_USERNAME=%s\nKC_BOOTSTRAP_ADMIN_PASSWORD=%s\n", administratorName, s.Password,
	)
}

// secretsOf returns the secrets of an outside world.
func secretsOf(directory string) (own secrets, err error) {
	text, err := fs.ReadFile(os.DirFS(directory), secretsFile)
	if err != nil {
		return secrets{}, err
	}
	err = json.Unmarshal(text, &own)
	return own, err
}

// ModelsCredential returns what the operator got from the provider of models of an outside world.
func ModelsCredential(directory string) (string, error) {
	own, err := secretsOf(directory)
	return own.Models, err
}

// Administrator changes the accounts of people.
type Administrator struct {
	client *http.Client
	own    secrets
}

// NewAdministrator returns the administrator of an outside world, who takes a way to its hosts.
func NewAdministrator(directory string, way http.RoundTripper) (*Administrator, error) {
	own, err := secretsOf(directory)
	return &Administrator{&http.Client{Transport: way, Timeout: pageWait}, own}, err
}

// Close ends the connections of the administrator.
func (a *Administrator) Close() { a.client.CloseIdleConnections() }

// Disable keeps somebody from signing in at the identity provider.
func (a *Administrator) Disable(ctx context.Context, name string) error {
	token, account, err := a.account(ctx, name)
	if err != nil {
		return err
	}
	account["enabled"] = false
	return a.send(ctx, message{
		http.MethodPut, accountsPlace + "/" + url.PathEscape(fmt.Sprint(account["id"])), token, plainType, account,
	}, nil)
}

// Enrol pushes somebody to the platform and returns under which name the platform knows them.
func (a *Administrator) Enrol(ctx context.Context, name string) (string, error) {
	_, account, err := a.account(ctx, name)
	if err != nil {
		return "", err
	}
	var made struct {
		ID string `json:"id"`
	}
	err = a.send(ctx, message{http.MethodPost, pushPlace, a.own.Push, scimType, object{
		"schemas":    []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"externalId": account["id"], "userName": name, "displayName": name, "active": true,
	}}, &made)
	return made.ID, err
}

// Suspend pushes that somebody may not use the platform any more. The name is the one of Enrol.
func (a *Administrator) Suspend(ctx context.Context, id string) error {
	return a.send(ctx, message{
		http.MethodPatch, pushPlace + "/" + url.PathEscape(id), a.own.Push, scimType, object{
			"schemas":    []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
			"Operations": []object{{"op": "replace", "path": "active", "value": false}},
		},
	}, nil)
}

// account returns the account of somebody at the identity provider, and a token with which the
// administrator may change it.
func (a *Administrator) account(ctx context.Context, name string) (token string, account object, err error) {
	var given struct {
		Token string `json:"access_token"`
	}
	err = a.send(ctx, message{
		http.MethodPost, administratorSite, "", formType, url.Values{
			"grant_type": {"password"}, "client_id": {administratorTool},
			"username": {administratorName}, "password": {a.own.Password},
		},
	}, &given)
	if err != nil {
		return "", nil, fmt.Errorf("the administrator gets no token: %w", err)
	}
	var found []object
	query := url.Values{"username": {name}, "exact": {"true"}}
	err = a.send(ctx, message{http.MethodGet, accountsPlace + "?" + query.Encode(), given.Token, "", nil}, &found)
	if err == nil && len(found) != 1 {
		err = fmt.Errorf("the identity provider has %d accounts with the name %s", len(found), name)
	}
	if err != nil {
		return "", nil, err
	}
	return given.Token, found[0], nil
}

// message is a request of the administrator. Its content is a form, or becomes JSON.
type message struct {
	method, address, token, media string
	content                       any
}

// text returns the content as it is sent.
func (m message) text() ([]byte, error) {
	switch content := m.content.(type) {
	case nil:
		return nil, nil
	case url.Values:
		return []byte(content.Encode()), nil
	default:
		return json.Marshal(content)
	}
}

// send sends a message and reads the answer. Whatever is no success is an error.
func (a *Administrator) send(ctx context.Context, sent message, into any) error {
	text, err := sent.text()
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, sent.method, sent.address, bytes.NewReader(text))
	if err != nil {
		return err
	}
	if sent.media != "" {
		request.Header.Set("Content-Type", sent.media)
	}
	if sent.token != "" {
		request.Header.Set("Authorization", "Bearer "+sent.token)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxPage))
	if err != nil {
		return err
	}
	if response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s %s: status %d: %s", sent.method, request.URL.Path, response.StatusCode, answer)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer, into)
}
