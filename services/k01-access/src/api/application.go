// How the web application gets into the browser (K01 LLD part 4, 3.1): the page at each of its addresses,
// the files that it is made of, and what somebody reads at an address where there is nothing.

package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

const (
	// assetOperation gives out what the page is made of.
	assetOperation = "getAsset"
	// forGood lets a browser keep a file: another content has another name.
	forGood = "public, max-age=31536000, immutable"
)

// Application is the web application as it was built.
type Application interface {
	// Page is the page with which it begins.
	Page() []byte
	// File returns a file that the page is made of with its media type, or nothing.
	File(name string) (content []byte, mediaType string, found bool)
}

// givenOut returns the operations that give out the application, with the form of their errors. They are
// the ones that the contract opens to everybody. The page is the same at each of its addresses; no browser
// keeps it, so everybody gets the files of this version.
func givenOut(application Application) (server.Handlers, map[string]server.Form) {
	page := func(context.Context, *server.Request) (*server.Answer, error) {
		return &server.Answer{Status: http.StatusOK, MediaType: pageType, Raw: application.Page()}, nil
	}
	handlers, forms := server.Handlers{}, map[string]server.Form{}
	for _, operation := range Web.Operations() {
		if operation.Public {
			handlers[operation.ID], forms[operation.ID] = page, withWayHome
		}
	}
	handlers[assetOperation] = func(_ context.Context, request *server.Request) (*server.Answer, error) {
		content, mediaType, found := application.File(request.Path["file"])
		if !found {
			return nil, Catalogue.New("invalid.not_found")
		}
		answer := &server.Answer{Status: http.StatusOK, MediaType: mediaType, Raw: content}
		return answer.WithHeader("Cache-Control", forGood), nil
	}
	return handlers, forms
}

// withWayHome is the form of errors at an address that somebody has opened in the browser: a page with a
// link to where the application begins.
func withWayHome(failure *problem.Problem) *server.Answer {
	what := explained(failure)
	what.Home = "/"
	return &server.Answer{Status: failure.Status, MediaType: pageType, Raw: rendered(page, what)}
}

// Nothing returns the form for an address that K01 does not have. Somebody who opens it in a browser gets
// a page; a program, and a script inside a page, gets a problem.
func Nothing(request *http.Request) server.Form {
	if request.Method == http.MethodGet && strings.Contains(request.Header.Get("Accept"), "text/html") {
		return withWayHome
	}
	return nil
}
