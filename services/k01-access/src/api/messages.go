// The queue of what people are to be told (K01 LLD 5.1): what components do with it at the inner door, and
// what people do with their messages at the outer one.

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	queued "github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// defaultLimit is how many messages a person gets who names no number (parameter limit of k01.api.v1).
const defaultLimit = 100

// channels are the ones that K01 has. any leaves the choice to K01, and that is the web.
var channels = []string{"", "any", "web"}

// Messages is the queue; postgres.Messages is one.
type Messages interface {
	// Send puts a message into the queue and answers with reply. The same message again changes nothing,
	// another one with its ID is queued.ErrOther.
	Send(ctx context.Context, request *server.Request, given *queued.Message,
		reply func(state queued.State) *server.Answer) (*server.Answer, error)
	// State says where a message of a component is, or returns queued.ErrUnknown.
	State(ctx context.Context, sender string, id wire.ID) (queued.State, error)
	// Withdraw takes a message of a component back from everybody who does not have it yet.
	Withdraw(ctx context.Context, sender string, id wire.ID) error
	// List returns a page of what a person finds, and notes that they have it. When the message before the
	// page is none of theirs, the error is queued.ErrUnknown.
	List(ctx context.Context, reader queued.Reader, page queued.Page) (*queued.List, error)
	// Count says how many messages a person has not seen. Nobody has got one because of that.
	Count(ctx context.Context, reader queued.Reader) (queued.Count, error)
	// See notes which of their messages a person has seen.
	See(ctx context.Context, person wire.Pseudonym, seen []wire.ID) error
}

// senders returns the handlers for the components that have something to say.
func senders(messages Messages) server.Handlers {
	way := &queueWay{messages}
	return server.Handlers{"sendMessages": way.take, "getMessages": way.count, "withdrawMessages": way.withdraw}
}

// queueWay answers components.
type queueWay struct{ messages Messages }

// take answers sendMessages.
func (w *queueWay) take(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var given struct {
		queued.Message

		Channel string `json:"channel"`
	}
	if err := request.Decode(&given); err != nil {
		return nil, err
	}
	if !slices.Contains(channels, given.Channel) {
		return nil, Catalogue.New("unavailable.not_built",
			problem.WithDetail("K01 cannot reach people over "+given.Channel+" yet"))
	}
	if err := given.Check(time.Now()); err != nil {
		return nil, notTaken(err)
	}
	content, err := wire.CanonicalJSON(request.Body)
	if err != nil {
		return nil, fmt.Errorf("compare the message %s with an earlier one: %w", given.ID, err)
	}
	given.Sender, given.Fingerprint = componentOf(request), wire.SHA256(content)
	answer, err := w.messages.Send(ctx, request, &given.Message, func(state queued.State) *server.Answer {
		return server.JSON(http.StatusAccepted, state)
	})
	if err != nil {
		return nil, notTaken(err)
	}
	return answer, nil
}

// count answers getMessages.
func (w *queueWay) count(ctx context.Context, request *server.Request) (*server.Answer, error) {
	state, err := w.messages.State(ctx, componentOf(request), wire.ID(request.Path["message"]))
	if err != nil {
		return nil, notTaken(err)
	}
	return server.JSON(http.StatusOK, state), nil
}

// withdraw answers withdrawMessages.
func (w *queueWay) withdraw(ctx context.Context, request *server.Request) (*server.Answer, error) {
	err := w.messages.Withdraw(ctx, componentOf(request), wire.ID(request.Path["message"]))
	if err != nil {
		return nil, notTaken(err)
	}
	return server.Empty(http.StatusNoContent), nil
}

// componentOf returns the number of the component that calls, whichever of its units it is.
func componentOf(request *server.Request) string {
	component, _, _ := strings.Cut(request.Call.Caller, "-")
	return component
}

// notTaken returns the problem for a component whose message does not go on.
func notTaken(err error) error {
	reason := ""
	switch {
	case errors.Is(err, queued.ErrUntil), errors.Is(err, queued.ErrLanguage):
		reason = "invalid.request"
	case errors.Is(err, queued.ErrOther):
		reason = "conflict.idempotency"
	case errors.Is(err, queued.ErrUnknown):
		reason = "invalid.not_found"
	default:
		return err
	}
	return Catalogue.New(reason, problem.WithDetail(err.Error()))
}

// readers returns the handlers for people.
func readers(messages Messages, sessions *session.Service) server.Handlers {
	way := &readerWay{messages, sessions}
	return server.Handlers{"myMessages": way.list, "seenMessages": way.see}
}

// readerWay answers people.
type readerWay struct {
	messages Messages
	sessions *session.Service
}

// list answers myMessages.
func (w *readerWay) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	open, err := w.sessions.Look(ctx, cookieOf(request.Original, sessionCookie))
	if err != nil {
		return nil, notOpen(err)
	}
	page := queued.Page{
		Language: request.Query.Get("language"), Before: wire.ID(request.Query.Get("before")), Limit: defaultLimit,
	}
	if given := request.Query.Get("limit"); given != "" {
		if page.Limit, err = strconv.Atoi(given); err != nil {
			return nil, err
		}
	}
	token := request.Call.Token
	found, err := w.messages.List(ctx, queued.Reader{Person: token.Subject, Area: token.Area, Areas: open.Areas}, page)
	if errors.Is(err, queued.ErrUnknown) {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("before is none of your messages"))
	}
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}

// see answers seenMessages.
func (w *readerWay) see(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var seen struct {
		Messages []wire.ID `json:"messages"`
	}
	if err := request.Decode(&seen); err != nil {
		return nil, err
	}
	if err := w.messages.See(ctx, request.Call.Token.Subject, seen.Messages); err != nil {
		return nil, err
	}
	return server.Empty(http.StatusNoContent), nil
}
