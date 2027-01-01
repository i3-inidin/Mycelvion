// Requests as handlers see them, answers as they return them, and the checks at both ends.

package server

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	jsonType    = "application/json"
	maxHeader   = 16 << 10
	sendTimeout = 30 * time.Second
)

// Request is a request that passed every check. Its body matches the contract.
type Request struct {
	Operation *contract.Operation
	Call      callctx.Call
	Path      map[string]string
	Query     url.Values
	Header    http.Header
	MediaType string
	Body      []byte
	// Original is the request as it came in, only for checks that cover method and address, such as a
	// proof of possession. Its body is already read.
	Original *http.Request

	place *place
}

// errBody marks a body that the schema of its contract allows although one of its values has not the form that
// the contract means, such as a hash that is too short or a whole number with a fraction. That is a mistake of
// the caller.
var errBody = errors.New("a value in the body is malformed")

// Decode reads the JSON body into a value. When a handler returns the error for a malformed value, the caller gets
// invalid.request with the place of the value, and never the value itself: nobody knows here whether it is a
// secret. Any other error means that the contract and the component do not fit together.
func (r *Request) Decode(into any) error {
	err := json.Unmarshal(r.Body, into)
	switch {
	case errors.Is(err, wire.ErrMalformed) || isWholeNumber(err):
		return fmt.Errorf("decode body of %s: %w: %s", r.Operation.ID, errBody, placeIn(err))
	case err != nil:
		return fmt.Errorf("decode body of %s: %w", r.Operation.ID, err)
	}
	return nil
}

// isWholeNumber reports whether a body could not be read because of a whole number that is written like 2.0 or 2e0,
// or is larger than the type of the component. JSON Schema takes both for an integer.
func isWholeNumber(err error) bool {
	where, known := errors.AsType[*json.SemanticError](err)
	if !known {
		return false
	}
	// The error has the value only when the type takes numbers, but not this one.
	number, valid := new(big.Rat).SetString(string(where.JSONValue))
	return where.JSONKind == '0' && valid && number.IsInt()
}

// placeIn returns where in a body the value is that could not be read, e.g. /expires.
func placeIn(err error) jsontext.Pointer {
	if where, known := errors.AsType[*json.SemanticError](err); known {
		return where.JSONPointer
	}
	return ""
}

// Answer is what a handler returns. Exactly one of Body, Raw and Stream is used.
type Answer struct {
	Status int
	Header http.Header
	// Body is encoded as JSON.
	Body any
	// Raw is sent as it is with the media type.
	Raw       []byte
	MediaType string
	// Stream writes Server-Sent Events until it returns. It returns nil only when the stream is
	// complete; an error ends it with the event error, if the contract has one.
	Stream func(events *Events) error
	// Run is set only when the handler has gone on with an earlier run than that of the request, such
	// as the run of a sign-in. The log and the answer name it then.
	Run wire.ID

	encoded   []byte
	operation *contract.Operation
	call      callctx.Call
	gate      Gate
}

// JSON returns an answer with a JSON body.
func JSON(status int, body any) *Answer {
	return &Answer{Status: status, Body: body, MediaType: jsonType}
}

// Empty returns an answer without a body.
func Empty(status int) *Answer {
	return &Answer{Status: status}
}

// Stream returns an answer that sends Server-Sent Events.
func Stream(write func(events *Events) error) *Answer {
	return &Answer{Status: http.StatusOK, MediaType: "text/event-stream", Stream: write}
}

// WithHeader adds a header to the answer.
func (a *Answer) WithHeader(name, value string) *Answer {
	if a.Header == nil {
		a.Header = http.Header{}
	}
	a.Header.Set(name, value)
	return a
}

// earlierRun returns the run with which a handler has gone on instead of that of the request, or nothing.
func earlierRun(answer *Answer, failure *problem.Problem) wire.ID {
	if failure != nil {
		return failure.Run
	}
	return answer.Run
}

// prepare encodes the answer and checks it against the contract. A provider that breaks its own
// contract is an error here, before any caller sees it. Without an operation there is nothing to check
// against: nobody has declared what a request for something unknown gets.
func (a *Answer) prepare(operation *contract.Operation) error {
	a.operation = operation
	if a.Stream != nil {
		return nil
	}
	a.encoded = a.Raw
	if a.Body != nil {
		encoded, err := json.Marshal(a.Body, json.Deterministic(true))
		if err != nil {
			return fmt.Errorf("encode the answer: %w", err)
		}
		a.encoded = encoded
	}
	if operation == nil {
		return nil
	}
	if err := operation.CheckResponse(a.Status, a.MediaType, a.encoded); err != nil {
		return fmt.Errorf("answer of %s: %w", operation.ID, err)
	}
	return nil
}

// read checks parameters and body of a request against the contract.
func (s *Server) read(
	r *http.Request, operation *contract.Operation, path map[string]string,
) (*Request, *problem.Problem) {
	invalid := func(err error) (*Request, *problem.Problem) {
		return nil, s.settings.Catalogue.New("invalid.request", problem.WithDetail(err.Error()), problem.WithCause(err))
	}
	for name, values := range r.Header {
		for _, value := range values {
			if len(value) > maxHeader {
				return invalid(fmt.Errorf("header %.64s is longer than 16 KB", name))
			}
		}
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return invalid(errors.New("query cannot be read"))
	}
	if err := operation.CheckParameters(path, query, r.Header); err != nil {
		return invalid(err)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, s.settings.BodyLimit+1))
	if err != nil {
		return invalid(errors.New("body cannot be read"))
	}
	if int64(len(body)) > s.settings.BodyLimit {
		return invalid(fmt.Errorf("body is larger than %d bytes", s.settings.BodyLimit))
	}
	mediaType, err := operation.CheckRequest(r.Header.Get("Content-Type"), body)
	if err != nil {
		return invalid(err)
	}
	return &Request{
		Operation: operation, Path: path, Query: query, Header: r.Header, MediaType: mediaType, Body: body,
		Original: r,
	}, nil
}

// setHeader sets the headers of every answer and those of this one.
func (a *Answer) setHeader(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	for name, values := range a.Header {
		header[name] = values
	}
}

// send writes an answer that prepare accepted.
func (a *Answer) send(w http.ResponseWriter) error {
	a.setHeader(w)
	if len(a.encoded) > 0 {
		w.Header().Set("Content-Type", a.MediaType)
	}
	w.WriteHeader(a.Status)
	if len(a.encoded) == 0 {
		// Even an empty body is an error of HTTP/2 where the status allows none.
		return nil
	}
	_, err := w.Write(a.encoded) //nolint:gosec // of the declared media type, and never sniffed
	return err
}
