// The forms of errors for callers from outside (K01 LLD part 4, 4). They learn the class of an error and
// what they can do, never the reason of a denial and never which component has failed.

package api

import (
	"bytes"
	"embed"
	"encoding/json/v2"
	"html/template"
	"io"
	"net/http"
	"strconv"
	plaintemplate "text/template"
	"time"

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
	// Run is the reference for support, Again the address for another try; both can be empty.
	Run   wire.ID
	Again string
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

// asProblem is the form of most errors: a problem without its origin and its hops. Only a caller whose
// request is wrong, or does not fit how things are, learns what is in the way.
func asProblem(failure *problem.Problem) *server.Answer {
	left := problem.Problem{
		Type: failure.Type, Title: failure.Title, Status: failure.Status, Code: failure.Code,
		Class: failure.Class, Retryable: failure.Retryable,
	}
	if failure.Class == problem.Invalid || failure.Class == problem.Conflict {
		left.Detail = failure.Detail
	}
	answer := server.JSON(failure.Status, left)
	answer.MediaType = problem.ContentType
	if failure.RetryAfter > 0 {
		seconds := (failure.RetryAfter + time.Second - 1) / time.Second
		answer.WithHeader("Retry-After", strconv.Itoa(int(seconds)))
	}
	return answer
}

// asPage is the form of errors on the way of a sign-in, with a link to begin again. Whoever was refused
// gets the chance to come as somebody else.
func asPage(failure *problem.Problem) *server.Answer {
	what := explained(failure)
	what.Again = "/sign-in"
	if failure.Class == problem.Forbidden {
		what.Again += "?fresh=true"
	}
	return &server.Answer{Status: failure.Status, MediaType: pageType, Raw: rendered(page, what)}
}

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
