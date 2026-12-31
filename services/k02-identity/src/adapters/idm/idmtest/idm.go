// The small IDM: it signs in whoever the test names, without asking for a password.

package idmtest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// Fault changes what the small IDM says. Each function may be nil.
type Fault struct {
	Metadata, Header, Claims func(said map[string]any)
	// Token changes the finished id_token.
	Token func(text string) string
	// Pass changes the answer with a token for the directory, and Account what the directory says about
	// a person. Directory can answer a request to the directory itself; then it returns true.
	Pass, Account func(said map[string]any)
	Directory     func(w http.ResponseWriter, r *http.Request) bool
}

// IDM is a small OpenID provider with one client. Its issuer is its address.
type IDM struct {
	*Site

	t        *testing.T
	mu       sync.Mutex
	client   Client
	person   *Person
	signedIn time.Time
	signer   *signer
	fault    Fault
	// asked has the request for every code that was not redeemed yet.
	asked map[string]url.Values

	// accounts and groups are in the directory. With the valid tokens K02 can read them, and passes has
	// the scopes of all of these.
	accounts []Account
	groups   []string
	valid    map[string]bool
	passes   []string
}

// New starts an IDM that ends with the test. It signs with RS256, as most IDMs do.
func New(t *testing.T) *IDM {
	t.Helper()
	made := &IDM{
		Site: newSite(t), t: t, signer: newSigner(t, RS256), asked: map[string]url.Values{}, valid: map[string]bool{},
	}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /.well-known/openid-configuration", made.metadata)
	routes.HandleFunc("GET /keys", made.keys)
	routes.HandleFunc("GET /authorize", made.authorize)
	routes.HandleFunc("POST /token", made.token)
	routes.HandleFunc("GET "+directoryPath+"/Users", made.guard(made.people))
	routes.HandleFunc("GET "+directoryPath+"/Users/{id}", made.guard(made.onePerson))
	routes.HandleFunc("GET "+directoryPath+"/Groups/{id}", made.guard(made.oneGroup))
	made.serve(routes)
	return made
}

// Register makes K02 the client of the IDM.
func (i *IDM) Register(client Client) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.client = client
}

// SignIn makes somebody the person at the browser, who has signed in some time ago.
func (i *IDM) SignIn(person Person, ago time.Duration) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.person, i.signedIn = &person, time.Now().Add(-ago)
}

// SignOut leaves nobody at the browser who can sign in.
func (i *IDM) SignOut() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.person = nil
}

// SignWith gives the IDM a new key and takes the old one out of its key set at once.
func (i *IDM) SignWith(algorithm string) {
	made := newSigner(i.t, algorithm)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.signer = made
}

// Say changes what the IDM says from now on.
func (i *IDM) Say(fault Fault) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.fault = fault
}

// metadata answers with what the IDM says about itself.
func (i *IDM) metadata(w http.ResponseWriter, _ *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.answer(w, http.StatusOK, changed(i.fault.Metadata, map[string]any{
		"issuer": i.Address, "jwks_uri": i.Address + "/keys",
		"authorization_endpoint": i.Address + "/authorize", "token_endpoint": i.Address + "/token",
		"token_endpoint_auth_methods_supported":          []string{"private_key_jwt"},
		"authorization_response_iss_parameter_supported": true,
	}))
}

// keys answers with the key set. The second key is not for signatures.
func (i *IDM) keys(w http.ResponseWriter, _ *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()
	other := map[string]any{"kty": "RSA", "use": "enc", "alg": "RSA-OAEP", "kid": "encryption", "e": "AQAB"}
	i.answer(w, http.StatusOK, map[string]any{"keys": []any{i.signer.public, other}})
}

// authorize sends the browser back with a code, or with an error when nobody is signed in.
func (i *IDM) authorize(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()
	query := r.URL.Query()
	redirect := query.Get("redirect_uri")
	if query.Get("client_id") != i.client.ID || !slices.Contains(i.client.Redirects, redirect) {
		http.Error(w, "no such client", http.StatusBadRequest)
		return
	}
	back := url.Values{"state": {query.Get("state")}, "iss": {i.Address}}
	if i.person == nil {
		back.Set("error", "access_denied")
	} else {
		code := rand.Text()
		i.asked[code] = query
		back.Set("code", code)
	}
	w.Header().Set("Location", redirect+"?"+back.Encode())
	w.WriteHeader(http.StatusFound)
}

// token redeems a code for an id_token, or gives K02 one of its own for the directory.
func (i *IDM) token(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.recognise(r.PostFormValue("client_assertion")); err != nil {
		i.t.Log("the IDM does not recognise K02:", err)
		i.answer(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
		return
	}
	if r.PostFormValue("grant_type") == "client_credentials" {
		i.admit(w, r)
		return
	}
	code := r.PostFormValue("code")
	asked, known := i.asked[code]
	delete(i.asked, code)
	challenge := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !known || base64.RawURLEncoding.EncodeToString(challenge[:]) != asked.Get("code_challenge") ||
		asked.Get("code_challenge_method") != "S256" || r.PostFormValue("redirect_uri") != asked.Get("redirect_uri") {
		i.answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		return
	}
	i.answer(w, http.StatusOK, map[string]any{"token_type": "Bearer", "id_token": i.idToken(asked)})
}

// recognise checks the statement with which K02 proves itself.
func (i *IDM) recognise(assertion string) error {
	message, err := jose.VerifyCompact(assertion, jose.Expectation{
		Type: "JWT", Algorithms: []jose.Algorithm{jose.ES256}, Key: jose.KeysOf(i.client.Keys, ""),
	})
	if err != nil {
		return err
	}
	var said struct {
		Issuer   string `json:"iss"`
		Subject  string `json:"sub"`
		Audience string `json:"aud"`
		Expires  int64  `json:"exp"`
	}
	if err := json.Unmarshal(message.Payload, &said); err != nil {
		return err
	}
	if said.Issuer != i.client.ID || said.Subject != i.client.ID || said.Audience != i.Address ||
		said.Expires < time.Now().Unix() {
		return jose.ErrRefused
	}
	return nil
}

// idToken returns what the IDM says about the person.
func (i *IDM) idToken(asked url.Values) string {
	now, signedIn := time.Now(), i.signedIn
	if asked.Get("prompt") == "login" {
		signedIn = now
	}
	claims := changed(i.fault.Claims, map[string]any{
		"iss": i.Address, "aud": i.client.ID, "sub": i.person.Subject, "nonce": asked.Get("nonce"),
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "auth_time": signedIn.Unix(),
		"acr": "1", "amr": []string{"pwd"}, "groups": i.person.Groups,
		"name": i.person.Display, "preferred_username": i.person.User, "email": i.person.Email,
	})
	text, err := i.signer.sign(i.fault.Header, claims)
	if err != nil {
		i.t.Errorf("sign an id_token: %v", err)
	}
	if i.fault.Token != nil {
		return i.fault.Token(text)
	}
	return text
}

// answer sends a document.
func (i *IDM) answer(w http.ResponseWriter, status int, content map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, content); err != nil {
		i.t.Errorf("answer of the IDM: %v", err)
	}
}

// changed applies a change, if there is one.
func changed(change func(map[string]any), said map[string]any) map[string]any {
	if change != nil {
		change(said)
	}
	return said
}
