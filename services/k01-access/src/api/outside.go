// What callers from outside find at the outer door (K01 LLD part 4): the contracts of K01 itself, what
// browsers and the customer's IDM need of K02, and the place of the web application.

package api

import (
	"maps"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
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
	// Identity and Directory call the two units of K02, Assistant K05 and Knowledge K09, for what is
	// passed on.
	Identity, Directory, Assistant, Knowledge *client.Client
	// SignIns lets people sign in, Sessions keeps them signed in, and Limits bounds what they ask for.
	SignIns  *signin.Service
	Sessions *session.Service
	Limits   *limit.Service
}

// Outside returns the contracts of the outer door.
func Outside(services Services) []server.Provided {
	forms := reduced(Web)
	forms["signIn"], forms["signedIn"] = asPage, asPage
	admitted := &admission{sessions: services.Sessions, limits: services.Limits}
	signIn, own := &signInWay{services.SignIns}, &sessionWay{services.Sessions}
	return []server.Provided{
		{Contract: Web, Outside: admitted.to(Web), Forms: forms, DuringHalt: alone, Handlers: server.Handlers{
			"signIn": signIn.begin, "signedIn": signIn.finish,
			"getSession": own.show, "chooseArea": own.choose, "signOut": own.leave,
		}},
		{Contract: API, Outside: admitted.to(API), Forms: reduced(API), Handlers: answered(services)},
		{Contract: Identity, Handlers: passedOn(services.Identity), Forms: map[string]server.Form{
			"authorize": asText, "callback": asText, "clientKeys": asProblem,
		}},
		provisioned(services.Directory),
	}
}

// answered returns the handlers for the operations of k01.api.v1 that another component answers.
func answered(services Services) server.Handlers {
	handlers := (&assistantWay{services.Assistant}).handlers()
	for operation, at := range map[string]string{"search": "retrieve", "cite": "getPassage"} {
		handlers[operation] = way{calls: services.Knowledge, component: "k09", operation: at}.pass
	}
	return handlers
}

// KnowledgeProvider describes K09.
func KnowledgeProvider(address string) client.Provider {
	return client.Provider{Workload: "k09", Address: address, Contract: Knowledge, Timeout: passTime}
}

// reduced gives all errors of a contract the form that may leave the installation.
func reduced(provided *contract.Contract) map[string]server.Form {
	forms := map[string]server.Form{}
	for _, operation := range provided.Operations() {
		forms[operation.ID] = asProblem
	}
	return forms
}

// Front is what callers from outside meet first. It protects every answer with headers, and it stands
// where the web application will be, which is not part of this version.
func Front(rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), protection)
		if r.URL.Path != "/" {
			rest.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", pageType)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotImplemented)
		_, _ = w.Write(rendered(page, shown{message: messages["not_available_yet"]}))
	})
}
