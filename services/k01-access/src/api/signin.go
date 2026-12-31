// How the browser of a person signs in (K01 LLD part 4, 2; operations signIn and signedIn).

package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// The cookies of K01. With this prefix, browsers take them only over TLS and from this host itself.
const (
	// signInCookie has the value by which K01 recognises a browser that has begun a sign-in.
	signInCookie = "__Host-k01-sign-in"
	// sessionCookie has the value that opens a session.
	sessionCookie = "__Host-k01-session"
)

// signInWay answers the operations of a sign-in.
type signInWay struct {
	service *signin.Service
}

// begin answers signIn. A browser that has several sign-ins under way, in several tabs, keeps one value
// for all of them. Only a page of K01 itself can begin one. Every other way here, such as a link of another site
// or in a mail, only gets the browser into the application, which looks first whether there is a session. The
// application learns over which connection the person is to sign in.
func (w *signInWay) begin(ctx context.Context, request *server.Request) (*server.Answer, error) {
	next, connection := cmp.Or(request.Query.Get("return_to"), "/"), request.Query.Get("connection")
	isOurs, err := fromHere(request.Original.Header)
	if err != nil {
		return nil, err
	}
	if !isOurs {
		if connection != "" {
			next += "?" + url.Values{"connection": {connection}}.Encode()
		}
		return server.Empty(http.StatusSeeOther).WithHeader("Location", next), nil
	}
	browser := cookieOf(request.Original, signInCookie)
	if len(browser) != len(rand.Text()) {
		browser = rand.Text()
	}
	address, err := w.service.Begin(ctx, signin.Wish{
		Page:       next,
		Connection: connection,
		Fresh:      request.Query.Get("fresh") == "true",
	}, browser, cookieOf(request.Original, sessionCookie))
	if err != nil {
		return nil, err
	}
	return onward(address, browser), nil
}

// fromHere reports whether the browser says that a page of K01 itself has sent a request. It says "none" for an
// address from outside the browser: that can be a bookmark, but also a link in a mail, which somebody else has
// chosen. When it says nothing, the application could not begin a sign-in either: the person would go back and
// forth, and nobody would know why.
func fromHere(header http.Header) (bool, error) {
	site := header.Get("Sec-Fetch-Site")
	if site == "" {
		return false, Catalogue.New("invalid.browser",
			problem.WithCause(errors.New("no Sec-Fetch-Site: a proxy has taken it away, or the browser is too old")))
	}
	return site == "same-origin", nil
}

// finish answers signedIn.
func (w *signInWay) finish(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query, browser := request.Query, cookieOf(request.Original, signInCookie)
	next, err := w.service.Finish(ctx, signin.Return{
		State: query.Get("state"), Issuer: query.Get("iss"), Code: query.Get("code"),
		Error: query.Get("error"), Class: query.Get("error_class"),
	}, browser)
	if err != nil {
		return nil, unfinished(err, next)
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
	return redirect(next.Address, opening(next.Session, 0))
}

// opening returns the cookie with the value of a session. Without an age it ends with the browser, with a
// negative one at once.
func opening(value string, age int) http.Cookie {
	return http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	}
}

// redirect sends a browser to an address and lets it keep a cookie.
func redirect(address string, cookie http.Cookie) *server.Answer {
	return keeping(server.Empty(http.StatusSeeOther).WithHeader("Location", address), cookie)
}

// keeping lets a browser keep a cookie, or forget it.
func keeping(answer *server.Answer, cookie http.Cookie) *server.Answer {
	return answer.WithHeader("Set-Cookie", cookie.String())
}

// unfinished returns the problem of a sign-in that ends without a session, in the run of the sign-in: this
// is the one under which K02 has its evidence entries. The page for the person learns the connection.
func unfinished(err error, next signin.Next) error {
	switch {
	case errors.Is(err, signin.ErrStale):
		err = because("invalid.sign_in", err)
	case errors.Is(err, signin.ErrRefused):
		err = because("forbidden.sign_in", err)
	case errors.Is(err, signin.ErrAway):
		err = because("unavailable.provider", err)
	case errors.Is(err, signin.ErrHalted):
		err = because("halted.provider", err)
	case errors.Is(err, signin.ErrUnusable):
		err = because("unavailable.configuration", err)
	}
	failure := *Catalogue.From(err)
	failure.Run = next.Run
	if next.Connection != "" {
		problem.WithCause(&over{next.Connection, failure.Unwrap()})(&failure)
	}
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
