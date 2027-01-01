// What callers from outside find at the outer door (K01 LLD part 4): the contracts of K01 itself, with the
// web application, and what browsers and the customer's IDM need of K02.

package api

import (
	"maps"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// protection are the headers of every answer. The application consists only of files of K01, and no page
// of somebody else may contain it or learn where somebody comes from.
var protection = http.Header{
	"Content-Security-Policy": {"default-src 'self'; base-uri 'none'; form-action 'self'; " +
		"frame-ancestors 'none'; object-src 'none'"},
	"Cross-Origin-Opener-Policy":   {"same-origin"},
	"Cross-Origin-Resource-Policy": {"same-origin"},
	"Referrer-Policy":              {"no-referrer"},
	"Strict-Transport-Security":    {"max-age=31536000"},
	"X-Content-Type-Options":       {"nosniff"},
}

// Services are what the outer door works with.
type Services struct {
	// Identity and Directory call the two units of K02 for what browsers and the customer's IDM want there.
	Identity, Directory *client.Client
	// Agents calls K02 for what it knows about agents.
	Agents *client.Client
	// Components calls the components that answer people, each by its number.
	Components map[string]*client.Client
	// SignIns lets people sign in, Sessions keeps them signed in, and Limits bounds what they ask for.
	SignIns  *signin.Service
	Sessions *session.Service
	Limits   *limit.Service
	// Halts says what stands still for a person. Refusals writes into the evidence chain who has wanted an area
	// that is not theirs.
	Halts    Halts
	Refusals server.Recorder
	// Messages is what people are to be told.
	Messages Messages
	// Application is the web application.
	Application Application
}

// Outside returns the contracts of the outer door.
func Outside(services Services) []server.Provided {
	forms := door.Problems(Web)
	forms["signedIn"] = notEnded
	handlers, own := givenOut(services.Application)
	maps.Copy(forms, own)
	admitted := &admission{sessions: services.Sessions, limits: services.Limits}
	signIn := &signInWay{services.SignIns}
	sessions := &sessionWay{services.Sessions, services.Messages, services.Halts, services.Refusals}
	maps.Copy(handlers, server.Handlers{
		"signIn": signIn.begin, "signedIn": signIn.finish,
		"getSession": sessions.show, "glanceAtSession": sessions.glance, "continueSession": sessions.goOn,
		"chooseArea": sessions.choose, "signOut": sessions.leave,
	})
	return []server.Provided{
		{
			Contract: Web, Outside: admitted.to(Web), Forms: forms, DuringHalt: ofSession(), Handlers: handlers,
			FormFor: map[string]func(*http.Request) server.Form{"signIn": notBegun},
		},
		{
			Contract: API, Outside: admitted.to(API), Forms: door.Problems(API), DuringHalt: halting,
			Handlers: answered(services),
		},
		{Contract: Identity, Handlers: passedOn(services.Identity), Forms: map[string]server.Form{
			"authorize": asText, "callback": asText, "clientKeys": door.Problem,
		}},
		provisioned(services.Directory),
	}
}

// Protected gives every answer to callers from outside the headers that protect it in a browser.
func Protected(rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), protection)
		rest.ServeHTTP(w, r)
	})
}
