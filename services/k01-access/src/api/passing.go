// How a request of a person gets to the component that has the answer, and what the person learns when that
// component refuses (K01 LLD part 4, 1.1).

package api

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// passTime bounds how long another component may take. It is longer than any time for which a contract lets
// a person ask.
const passTime = 15 * time.Second

// way leads to one operation of another component.
type way struct {
	calls     *client.Client
	component string
	operation string
	// always are parameters of the query that the component gets with every request.
	always url.Values
}

// pass lets the component answer the request. It gets what the contract of K01 knows and has checked, and
// nothing else that came from outside. For which area the request is meant K01 has compared itself; the
// component has the token.
func (w way) pass(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query, header := known(request, "query", request.Query), known(request, "header", request.Header)
	maps.Copy(query, w.always)
	header.Del(areaHeader)
	return w.send(ctx, client.Input{
		Path: request.Path, Query: query, Header: header,
		Raw: request.Body, MediaType: request.MediaType,
	})
}

// known returns the parameters in the query or the header that the contract names. Any other one was not
// checked.
func known[Values ~map[string][]string](request *server.Request, place string, given Values) Values {
	left := Values{}
	for _, parameter := range request.Operation.Parameters {
		if values := given[parameter.Name]; parameter.In == place && len(values) > 0 {
			left[parameter.Name] = values
		}
	}
	return left
}

// send asks in the name of the person and returns the answer as it is.
func (w way) send(ctx context.Context, input client.Input) (*server.Answer, error) {
	ctx, end := context.WithTimeout(ctx, passTime)
	defer end()
	given, err := w.calls.Call(ctx, w.operation, input, nil)
	if err != nil {
		return nil, w.refusal(err)
	}
	return &server.Answer{Status: given.Status, Raw: given.Body, MediaType: given.Header.Get("Content-Type")}, nil
}

// refusal returns what an error of the component means for the person. The library takes a refusal because
// of the request for a defect of its caller; here it is about what the person has sent, so they learn what
// they can do about it. Of a conflict only the title leaves, which is a fixed text. The origin stays in the
// log and in the evidence chain.
func (w way) refusal(err error) error {
	received, answered := client.Received(err)
	if !answered {
		return err
	}
	reason, detail := "", cmp.Or(received.Detail, received.Title)
	switch {
	case received.HasReason("invalid.context"):
		return err // K01 makes the context, not the person
	case received.HasReason("invalid.not_found"):
		reason = "invalid.not_found"
	case received.Class == problem.Invalid:
		reason = "invalid.request"
	case received.Class == problem.Conflict:
		reason, detail = "conflict.state", received.Title
	case received.HasReason("unavailable.overloaded"):
		reason = "unavailable.overloaded"
	default:
		return err
	}
	return Catalogue.New(reason, problem.Via(w.component, w.operation, received),
		problem.WithDetail(detail), problem.WithRetryAfter(received.RetryAfter))
}
