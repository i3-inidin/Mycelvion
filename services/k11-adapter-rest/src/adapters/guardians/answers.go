// What a guardian answers. Its header says who speaks; an answer without it is none.

package guardians

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

// maxAnswer is the longest text that a guardian writes itself.
const maxAnswer = 1 << 20

// stopped is the answer of a guardian that has sent nothing to its tool.
type stopped struct {
	problem *problem.Problem
	token   wire.ID
}

func (s stopped) Error() string { return "the guardian has stopped the request: " + s.problem.Code }

// lost is the error of a request that the guardian may have got, without an answer that says something.
type lost struct{ cause error }

func (l lost) Error() string { return "no answer that says something: " + l.cause.Error() }

// unread returns why an answer could not be read. net/http quotes the bytes that it does not understand, and
// they can be anything, so only the ends that have no content keep their own words.
func unread(err error) error {
	for _, end := range []error{context.DeadlineExceeded, context.Canceled, io.ErrUnexpectedEOF, io.EOF} {
		if errors.Is(err, end) {
			return end
		}
	}
	return errors.New("the connection broke, or the answer is not in the form of HTTP")
}

// readRoutes reads the answer to the question which requests a guardian takes.
func readRoutes(response *http.Response) (actions.Routes, error) {
	said, err := speaker(response)
	switch {
	case err != nil:
		return actions.Routes{}, err
	case said == "stopped":
		return actions.Routes{}, readStop(response)
	case said != "routes" || response.StatusCode != http.StatusOK:
		return actions.Routes{}, fmt.Errorf("status %d without the routes", response.StatusCode)
	}
	var routes actions.Routes
	text, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return actions.Routes{}, fmt.Errorf("read the routes: %w", unread(err))
	}
	if err := routesContract.CheckDocument(text); err != nil {
		return actions.Routes{}, err
	}
	if err := json.Unmarshal(text, &routes); err != nil {
		return actions.Routes{}, fmt.Errorf("read the routes: %w", err)
	}
	return routes, nil
}

// readAnswer reads the answer to a request for the tool. What the tool has written stays unread: the gateway
// learns only the status.
func readAnswer(response *http.Response) (actions.Answer, error) {
	said, err := speaker(response)
	switch {
	case err != nil:
		return actions.Answer{}, err
	case said == "forwarded":
		return actions.Answer{Kind: actions.Forwarded, Status: response.StatusCode}, nil
	case said == "stopped":
		return actions.Answer{}, readStop(response)
	}
	return actions.Answer{}, fmt.Errorf("status %d without a word about the request", response.StatusCode)
}

// speaker returns what the guardian says about an answer.
func speaker(response *http.Response) (string, error) {
	said := response.Header.Values(verdict)
	if len(said) != 1 {
		return "", errors.New("the answer does not say that it comes from a guardian")
	}
	return said[0], nil
}

// readStop reads why a guardian has sent nothing. It returns stopped, or another error if the answer does not
// keep its contract; then nothing in it counts.
func readStop(response *http.Response) error {
	text, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("read why the guardian has stopped: %w", unread(err))
	}
	if err := stopContract.CheckDocument(text); err != nil {
		return err
	}
	received, err := problem.Decode(text)
	if err != nil {
		return err
	}
	if received.Status != response.StatusCode {
		return fmt.Errorf("%s with status %d", received.Code, response.StatusCode)
	}
	var beside struct {
		Token wire.ID `json:"token"`
	}
	if err := json.Unmarshal(text, &beside); err != nil {
		return fmt.Errorf("read why the guardian has stopped: %w", err)
	}
	return stopped{received, beside.Token}
}
