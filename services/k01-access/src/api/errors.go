// The forms of errors that a person reads in the browser (K01 LLD part 4, 4). All others leave as
// door.Problem: a caller learns the class of an error, never its reason nor which component has failed.

package api

import (
	"bytes"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	plaintemplate "text/template"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The media types of errors that a person reads in the browser: pages of K01, and texts for the
// operations of K02.
const (
	pageType = "text/html; charset=utf-8"
	textType = "text/plain; charset=utf-8"
)

// signInPath is where a sign-in begins.
const signInPath = "/sign-in"

//go:embed pages
var pages embed.FS

// The two layouts of a message: as a page, and as the text that the contract of K02 has.
var (
	page  = template.Must(template.ParseFS(pages, "pages/message.html"))
	plain = plaintemplate.Must(plaintemplate.ParseFS(pages, "pages/message.txt"))
)

// messages has what a person reads for each key person_message of the error catalogue. A page has both
// languages, because an error can come before anybody knows which one the person reads.
var messages = mustRead("pages/messages.json")

// message is a text in the languages of the platform.
type message struct {
	German  string `json:"de"`
	English string `json:"en"`
}

// mustRead reads the messages. A broken file is an error of the build.
func mustRead(name string) map[string]message {
	text, err := pages.ReadFile(name)
	if err != nil {
		panic(err)
	}
	var read map[string]message
	if err := json.Unmarshal(text, &read); err != nil {
		panic(err)
	}
	return read
}

// layout is a template of one of the two packages.
type layout interface {
	Execute(into io.Writer, data any) error
}

// shown is what a layout shows.
type shown struct {
	message
	// Run is the reference for support, Again the address for another try, and Home the one where the
	// application begins; each can be empty.
	Run         wire.ID
	Again, Home string
	// Reload stands for a link to the address that is open already.
	Reload bool
}

// rendered returns a message in a layout.
func rendered(into layout, what shown) []byte {
	var text bytes.Buffer
	_ = into.Execute(&text, what) // never fails: a buffer takes everything, and all fields are there
	return text.Bytes()
}

// explained returns what a person reads about an error.
func explained(failure *problem.Problem) shown {
	entry, _ := Catalogue.Entry(failure.Code)
	return shown{message: messages[entry.PersonMessage], Run: failure.Run}
}

// notBegun returns the form of errors at the begin of a sign-in. For a page of K01 its link opens the same
// address once more, with everything that it names. If the address itself is wrong, the link leaves everything
// out: the first connection is always there. K01 can refuse a request before begin has seen it, as when it has
// too much to do. A click on this page comes from K01, so the link of somebody else must not go on from here: it
// leads to the application, as begin does. Nothing helps a browser that is not supported, so it gets no link.
func notBegun(request *http.Request) server.Form {
	isOurs, _ := fromHere(request.Header) // a request that does not say it counts as one of somebody else
	query := url.Values{}
	if connection := request.URL.Query().Get("connection"); connection != "" {
		query.Set("connection", connection)
	}
	return func(failure *problem.Problem) *server.Answer {
		what, isWrong := explained(failure), failure.Class == problem.Invalid
		switch {
		case failure.HasReason("invalid.browser"):
		case !isOurs && isWrong:
			what.Home = "/"
		case !isOurs:
			what.Home = (&url.URL{Path: "/", RawQuery: query.Encode()}).String()
		case isWrong:
			what.Again = signInPath
		default:
			what.Reload = true
		}
		return &server.Answer{Status: failure.Status, MediaType: pageType, Raw: rendered(page, what)}
	}
}

// notEnded is the form of errors when the browser comes back from K02, with a link to begin again over the
// same connection, unless K02 has it no more. Whoever was refused gets the chance to come as somebody else.
func notEnded(failure *problem.Problem) *server.Answer {
	what, query := explained(failure), url.Values{}
	if before, named := errors.AsType[*over](failure); named && !failure.HasReason("invalid.connection") {
		query.Set("connection", before.connection)
	}
	if failure.Class == problem.Forbidden {
		query.Set("fresh", "true")
	}
	what.Again = (&url.URL{Path: signInPath, RawQuery: query.Encode()}).String()
	return &server.Answer{Status: failure.Status, MediaType: pageType, Raw: rendered(page, what)}
}

// over is the cause of a sign-in without a session, with the connection that it named.
type over struct {
	connection string
	cause      error
}

// Error implements error. The text is for logs.
func (o *over) Error() string {
	if o.cause == nil {
		return fmt.Sprintf("over the connection %q", o.connection)
	}
	return fmt.Sprintf("over the connection %q: %v", o.connection, o.cause)
}

// Unwrap returns the cause, or nil.
func (o *over) Unwrap() error { return o.cause }

// asText is the form of errors on the way to K02. The contract has three statuses for it, for what the
// person can do.
func asText(failure *problem.Problem) *server.Answer {
	status := http.StatusInternalServerError
	switch failure.Class {
	case problem.Invalid, problem.Forbidden, problem.Conflict:
		status = http.StatusBadRequest
	case problem.Halted, problem.Unavailable:
		status = http.StatusServiceUnavailable
	}
	return &server.Answer{Status: status, MediaType: textType, Raw: rendered(plain, explained(failure))}
}
