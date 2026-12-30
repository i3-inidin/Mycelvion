// How the browser of a person signs in (K01 LLD part 4, 2; operation signIn).

package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// signInCookie has the value by which K01 recognises a browser that has begun a sign-in. With this
// prefix, browsers take the cookie only over TLS and from this host itself.
const signInCookie = "__Host-k01-sign-in"

// signIn returns the handlers of a sign-in.
func signIn(service *signin.Service) server.Handlers {
	way := &signInWay{service: service}
	return server.Handlers{"signIn": way.begin}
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

// onward sends a browser to K02. The cookie comes along when K02 sends it back from there.
func onward(address, browser string) *server.Answer {
	cookie := http.Cookie{
		Name: signInCookie, Value: browser, Path: "/", MaxAge: int(signin.AttemptLife.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	return server.Empty(http.StatusSeeOther).
		WithHeader("Location", address).WithHeader("Set-Cookie", cookie.String())
}

// cookieOf returns the value of a cookie, or nothing.
func cookieOf(request *http.Request, name string) string {
	cookie, err := request.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}
