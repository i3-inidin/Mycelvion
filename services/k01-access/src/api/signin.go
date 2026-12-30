// How the browser of a person signs in (K01 LLD part 4, 2; operations signIn and signedIn).

package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// The cookies of K01. With this prefix, browsers take them only over TLS and from this host itself.
const (
	// signInCookie has the value by which K01 recognises a browser that has begun a sign-in.
	signInCookie = "__Host-k01-sign-in"
	// sessionCookie has the value that opens a session.
	sessionCookie = "__Host-k01-session"
)

// signIn returns the handlers of a sign-in.
func signIn(service *signin.Service) server.Handlers {
	way := &signInWay{service: service}
	return server.Handlers{"signIn": way.begin, "signedIn": way.finish}
}

// signInWay answers the operations of a sign-in.
type signInWay struct {
	service *signin.Service
}

// begin answers signIn. A browser that has several sign-ins under way, in several tabs, keeps one value
// for all of them.
func (w *signInWay) begin(ctx context.Context, request *server.Request) (*server.Answer, error) {
	browser := cookieOf(request.Original, signInCookie)
	if len(browser) != len(rand.Text()) {
		browser = rand.Text()
	}
	address, err := w.service.Begin(ctx, signin.Wish{
		Page:       cmp.Or(request.Query.Get("return_to"), "/"),
		Connection: request.Query.Get("connection"),
		Fresh:      request.Query.Get("fresh") == "true",
	}, browser)
	if err != nil {
		return nil, err
	}
	return onward(address, browser), nil
}

// finish answers signedIn.
func (w *signInWay) finish(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query, browser := request.Query, cookieOf(request.Original, signInCookie)
	next, err := w.service.Finish(ctx, signin.Return{
		State: query.Get("state"), Issuer: query.Get("iss"), Code: query.Get("code"), Error: query.Get("error"),
	}, browser)
	if err != nil {
		return nil, unfinished(err, next.Run)
	}
	answer := onward(next.Address, browser)
	if next.Session != "" {
		answer = arrived(next)
	}
	answer.Run = next.Run
	return answer, nil
}

// onward sends a browser to K02. The cookie comes along when K02 sends it back from there.
func onward(address, browser string) *server.Answer {
	return redirect(address, http.Cookie{
		Name: signInCookie, Value: browser, Path: "/", MaxAge: int(signin.AttemptLife.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}

// arrived sends a browser with a new session to the application. No other site can make the browser send
// this cookie, not even with a link.
func arrived(next signin.Next) *server.Answer {
	return redirect(next.Address, http.Cookie{
		Name: sessionCookie, Value: next.Session, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

// redirect sends a browser to an address and lets it keep a cookie.
func redirect(address string, cookie http.Cookie) *server.Answer {
	return server.Empty(http.StatusSeeOther).
		WithHeader("Location", address).WithHeader("Set-Cookie", cookie.String())
}

// unfinished returns the problem of a sign-in that ends without a session, in the run of the sign-in: this
// is the one under which K02 has its evidence entries.
func unfinished(err error, run wire.ID) error {
	switch {
	case errors.Is(err, signin.ErrStale):
		err = Catalogue.New("invalid.sign_in", problem.WithCause(err))
	case errors.Is(err, signin.ErrRefused):
		err = Catalogue.New("forbidden.sign_in", problem.WithCause(err))
	case errors.Is(err, signin.ErrAway):
		err = Catalogue.New("unavailable.provider", problem.WithCause(err))
	}
	failure := *Catalogue.From(err)
	failure.Run = run
	return &failure
}

// cookieOf returns the value of a cookie, or nothing.
func cookieOf(request *http.Request, name string) string {
	cookie, err := request.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}
