// Clients: the units of K01 over which people sign in, and what each may ask for (K02 LLD part 4, 3).

package signin

import (
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Client is a unit of K01 over which people sign in.
type Client struct {
	// Name is the one in its certificate.
	Name string
	// Redirects are the only addresses to which the browser of a person goes back.
	Redirects []string
	// Scope is what the tokens of people are for at most.
	Scope tokens.Scope
}

// Clients are the listed units by their client_id, which is the pseudonym of the unit.
type Clients map[wire.Pseudonym]Client

// NewClients returns the clients of an installation. Each unit is listed once.
func NewClients(listed ...Client) (Clients, error) {
	clients := make(Clients, len(listed))
	for _, client := range listed {
		id := tokens.Holder{Name: client.Name}.Pseudonym()
		if _, twice := clients[id]; twice || len(client.Redirects) == 0 || len(client.Scope) == 0 {
			return nil, fmt.Errorf("client %q is listed twice, or has no redirect address or no scope", client.Name)
		}
		clients[id] = client
	}
	return clients, nil
}

// Request is what a client asks for when somebody is to sign in over it.
type Request struct {
	// Client is the client_id.
	Client   wire.Pseudonym `json:"client"`
	Redirect string         `json:"redirect"`
	// State comes back with the browser, Nonce with the id_token.
	State string `json:"state"`
	Nonce string `json:"nonce"`
	// Scope is empty when the client wants everything that is registered for it.
	Scope tokens.Scope `json:"scope"`
	// Challenge ties the code to whoever asked for it (RFC 7636), Key to a key of the client (RFC
	// 9449, 10).
	Challenge string `json:"challenge"`
	Key       string `json:"key"`
	// Connection is the ID of the IDM; empty means the first one.
	Connection string `json:"connection"`
	// Again asks for a new sign-in even if the IDM still knows the person.
	Again bool `json:"again"`
	// MaxAge is how many seconds ago the person may have signed in; zero leaves it to the IDM.
	MaxAge int `json:"max_age"`
}

// Fault says that a request cannot be accepted, whoever sits at the browser.
type Fault struct {
	// Answer is the error of OAuth for the client.
	Answer string

	cause error
}

// Error implements error. The text is for the log.
func (f *Fault) Error() string { return fmt.Sprintf("request for a sign-in: %v", f.cause) }

// Unwrap returns what exactly is wrong.
func (f *Fault) Unwrap() error { return f.cause }

// InvalidClient is the answer to whoever is not the client they say they are.
const InvalidClient = "invalid_client"

// admit checks a request of the unit with the given name in its certificate, and returns it with the
// scope that tokens can get.
func (c Clients) admit(name string, request Request) (Request, error) {
	client, listed := c[request.Client]
	if !listed || client.Name != name {
		return request, &Fault{InvalidClient, fmt.Errorf("%s is not the client %.80q", name, request.Client)}
	}
	if !slices.Contains(client.Redirects, request.Redirect) {
		return request, &Fault{"invalid_request", errors.New("the redirect address is not registered")}
	}
	scope, within := client.Scope.Narrow(request.Scope)
	if !within {
		return request, &Fault{"invalid_scope", errors.New("the scope is wider than the registered one")}
	}
	request.Scope = scope
	return request, nil
}
