// Tests of K02 as a client of an IDM (K02 LLD part 4, 1).

package idm_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

const (
	home     = "https://k02.example.org/v1/callback/staff"
	clientID = "mycelvion"
	patience = 30 * time.Second
)

var ada = idmtest.Person{
	Subject: "7f1c", User: "ada", Display: "Ada Example", Email: "ada@example.org", Groups: []string{"g-staff"},
}

// external signs with ES256, as K18 does for K02 at an IDM.
type external struct {
	private *ecdsa.PrivateKey
	public  jose.PublicKey
}

func newExternal(t *testing.T) *external {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := jose.NewPublicKey("", private.Public())
	if err != nil {
		t.Fatal(err)
	}
	return &external{private, public}
}

func (e *external) SigningKey(context.Context) (jose.KeyInfo, error) {
	return jose.KeyInfo{KeyID: e.public.KeyID, Algorithm: jose.ES256}, nil
}

func (e *external) Sign(_ context.Context, _ jose.KeyInfo, message []byte) ([]byte, error) {
	digest := sha256.Sum256(message)
	r, s, err := ecdsa.Sign(rand.Reader, e.private, digest[:])
	if err != nil {
		return nil, err
	}
	return append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...), nil
}

// client returns how an IDM knows K02.
func (e *external) client(t *testing.T) idmtest.Client {
	t.Helper()
	keys, err := jose.NewKeySet(e.public)
	if err != nil {
		t.Fatal(err)
	}
	return idmtest.Client{ID: clientID, Redirects: []string{home}, Keys: keys}
}

// settings returns the configuration of a connection.
func settings(issuer, anchor string) idm.Settings {
	return idm.Settings{
		ID: "staff", Issuer: issuer, ClientID: clientID, Redirect: home, Anchor: anchor,
		Scopes: []string{"profile", "email"}, SubjectClaim: "sub", GroupsClaim: "groups",
	}
}

// connect opens a connection and keeps it running until the test ends.
func connect(t *testing.T, chosen idm.Settings, own jose.Signer) *idm.Connection {
	t.Helper()
	connection, err := idm.Open(chosen, own, slog.New(slog.NewTextHandler(t.Output(), nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = connection.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-ended
	})
	return connection
}

// await returns when a connection works, or fails for a reason with the given words.
func await(t *testing.T, connection *idm.Connection, words string) {
	t.Helper()
	var last error
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		last = connection.State()
		if (words == "" && last == nil) || (words != "" && last != nil && strings.Contains(last.Error(), words)) {
			return
		}
	}
	t.Fatalf("the state is %v and not %q", last, words)
}

// attempt returns a new sign-in.
func attempt() signin.Attempt {
	return signin.Attempt{State: rand.Text(), Nonce: rand.Text(), Verifier: rand.Text() + rand.Text()}
}

// visit lets the person at the browser sign in at the small IDM and returns what K02 makes of it.
func visit(
	t *testing.T, there *idmtest.IDM, connection *idm.Connection, one signin.Attempt,
) (*signin.Statement, error) {
	t.Helper()
	browser := idmtest.NewBrowser(t, home, there.Way())
	return complete(t, connection, one, browser.Open(begin(t, connection, one)))
}

// begin returns the address at the IDM at which an attempt starts.
func begin(t *testing.T, connection *idm.Connection, one signin.Attempt) string {
	t.Helper()
	address, err := connection.Begin(one)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

// complete returns what K02 makes of the address to which an IDM has sent the browser back.
func complete(
	t *testing.T, connection *idm.Connection, one signin.Attempt, back *url.URL,
) (*signin.Statement, error) {
	t.Helper()
	if back == nil || back.Query().Get("state") != one.State {
		t.Fatalf("the browser comes back to %v", back)
	}
	said := back.Query()
	return connection.Complete(t.Context(), one, signin.Answer{
		Code: said.Get("code"), Issuer: said.Get("iss"), Error: said.Get("error"),
	})
}

// refused checks that somebody was not signed in for a reason.
func refused(t *testing.T, err error, reason signin.Reason) {
	t.Helper()
	var refusal *signin.Refusal
	if !errors.As(err, &refusal) || refusal.Reason != reason {
		t.Errorf("%v instead of %s", err, reason)
	}
}

func TestTheIDMSaysWhoSomebodyIs(t *testing.T) {
	t.Parallel()
	there, own := idmtest.New(t), newExternal(t)
	there.Register(own.client(t))
	there.SignIn(ada, time.Hour)
	connection := connect(t, settings(there.Address, there.Anchor), own)
	await(t, connection, "")
	// Each time the IDM has a new key, which K02 has not seen yet.
	for _, algorithm := range []string{idmtest.RS256, idmtest.MLDSA65} {
		there.SignWith(algorithm)
		said, err := visit(t, there, connection, attempt())
		if err != nil {
			t.Fatal(err)
		}
		names := directory.Names{Display: ada.Display, User: ada.User, Email: ada.Email}
		if said.Subject != (directory.Subject{Issuer: there.Address, ID: ada.Subject}) || said.Names != names ||
			!slices.Equal(said.Groups, ada.Groups) {
			t.Errorf("%s: the IDM says %+v", algorithm, said)
		}
		if age := time.Since(said.SignedIn); age < time.Hour || age > time.Hour+time.Minute {
			t.Errorf("%s: signed in %s ago", algorithm, age)
		}
		if said.Class != "1" || !slices.Equal(said.Methods, []string{"pwd"}) || said.Assertion == "" {
			t.Errorf("%s: signed in with %s, %v, %q", algorithm, said.Class, said.Methods, said.Assertion)
		}
	}
}

func TestAFreshSignInIsFresh(t *testing.T) {
	t.Parallel()
	there, own := idmtest.New(t), newExternal(t)
	there.Register(own.client(t))
	there.SignIn(ada, 10*time.Minute)
	connection := connect(t, settings(there.Address, there.Anchor), own)
	await(t, connection, "")
	fresh := attempt()
	fresh.MaxAge = 5 * time.Minute
	_, err := visit(t, there, connection, fresh)
	refused(t, err, signin.SignInTime)
	again := attempt()
	again.MaxAge, again.Again = 5*time.Minute, true
	if said, err := visit(t, there, connection, again); err != nil || time.Since(said.SignedIn) > time.Minute {
		t.Errorf("after a new sign-in: %+v, %v", said, err)
	}
}
