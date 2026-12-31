// The conversations of a person: list, begin, read and delete (K05 LLD 3).

package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/line"
)

// standardPage is the size of a list when the caller names none.
const standardPage = 50

// Kept are the conversations that the unit keeps.
type Kept interface {
	Start(
		ctx context.Context, owner conversations.Owner, channel, language string,
	) (conversations.Conversation, error)
	List(
		ctx context.Context, owner conversations.Owner, before wire.ID, most int,
	) ([]conversations.Conversation, error)
	Read(
		ctx context.Context, owner conversations.Owner, id wire.ID,
	) (conversations.Conversation, []conversations.Turn, error)
	Close(ctx context.Context, owner conversations.Owner, id wire.ID) (endings.Ending, error)
}

// Finisher destroys the content of conversations that have ended.
type Finisher interface {
	Finish(ctx context.Context, ending endings.Ending) (bool, error)
}

// Conversations returns the handlers of the operations on conversations.
func Conversations(kept Kept, finisher Finisher, log *slog.Logger) server.Handlers {
	with := &conversationHandlers{kept, finisher, log}
	return server.Handlers{
		"listConversations": with.list, "startConversation": with.start,
		"getConversation": with.read, "deleteConversation": with.remove,
	}
}

// conversationHandlers answers the operations on conversations.
type conversationHandlers struct {
	kept     Kept
	finisher Finisher
	log      *slog.Logger
}

// conversationForm is Conversation in the contract.
type conversationForm struct {
	ID           wire.ID        `json:"id"`
	Title        string         `json:"title,omitzero"`
	Channel      string         `json:"channel,omitzero"`
	Created      wire.Timestamp `json:"created"`
	LastActivity wire.Timestamp `json:"last_activity"`
}

// conversationWithTurns is ConversationWithTurns in the contract.
type conversationWithTurns struct {
	Conversation conversationForm `json:",embed"`
	Turns        []answers.Answer `json:"turns"`
}

// formOf returns a conversation as the contract has it.
func formOf(each conversations.Conversation) conversationForm {
	return conversationForm{each.ID, each.Title, each.Channel, wire.At(each.Created), wire.At(each.Active)}
}

// withTurns returns a conversation with its turns as the contract has it.
func withTurns(each conversations.Conversation, turns []conversations.Turn) conversationWithTurns {
	form := conversationWithTurns{Conversation: formOf(each), Turns: make([]answers.Answer, len(turns))}
	for index, turn := range turns {
		form.Turns[index] = turn.Answer
	}
	return form
}

// list answers listConversations.
func (h *conversationHandlers) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	owner, err := ownerOf(request)
	if err != nil {
		return nil, err
	}
	most := standardPage
	if limit := request.Query.Get("limit"); limit != "" {
		if most, err = strconv.Atoi(limit); err != nil {
			return nil, Catalogue.New("invalid.request", problem.WithCause(err))
		}
	}
	found, err := h.kept.List(ctx, owner, wire.ID(request.Query.Get("before")), most)
	if err != nil {
		return nil, err
	}
	forms := make([]conversationForm, len(found))
	for index, each := range found {
		forms[index] = formOf(each)
	}
	return server.JSON(http.StatusOK, forms), nil
}

// start answers startConversation.
func (h *conversationHandlers) start(ctx context.Context, request *server.Request) (*server.Answer, error) {
	owner, err := ownerOf(request)
	if err != nil {
		return nil, err
	}
	var wish struct {
		Channel  string `json:"channel"`
		Language string `json:"language"`
	}
	if len(request.Body) > 0 {
		if err := request.Decode(&wish); err != nil {
			return nil, err
		}
	}
	made, err := h.kept.Start(ctx, owner, wish.Channel, wish.Language)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, formOf(made)), nil
}

// read answers getConversation.
func (h *conversationHandlers) read(ctx context.Context, request *server.Request) (*server.Answer, error) {
	owner, err := ownerOf(request)
	if err != nil {
		return nil, err
	}
	found, turns, err := h.kept.Read(ctx, owner, wire.ID(request.Path["conversation"]))
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, withTurns(found, turns)), nil
}

// remove answers deleteConversation. As soon as the conversation is closed it does not exist for the
// person any more; whatever keeps the content from going now is not theirs to solve.
func (h *conversationHandlers) remove(ctx context.Context, request *server.Request) (*server.Answer, error) {
	owner, err := ownerOf(request)
	if err != nil {
		return nil, err
	}
	ending, err := h.kept.Close(ctx, owner, wire.ID(request.Path["conversation"]))
	if err != nil {
		return nil, refusal(err)
	}
	gone, err := h.finisher.Finish(ctx, ending)
	if err != nil {
		h.log.Warn("a closed conversation keeps its content for now", "run", request.Call.Run, "error", err)
	}
	if !gone {
		return server.Empty(http.StatusAccepted), nil
	}
	return server.Empty(http.StatusNoContent), nil
}

// ownerOf returns the person and the area of a call. Conversations belong to people; an agent asks its
// questions, and has nothing to look for in what its person has asked (K05 LLD 5).
func ownerOf(request *server.Request) (conversations.Owner, error) {
	token := request.Call.Token
	if _, agent := token.Agent(); agent || token.Step != nil || !token.Subject.IsPerson() {
		return conversations.Owner{}, Catalogue.New("forbidden.denied",
			problem.WithCause(errors.New("conversations are only for the person they belong to")))
	}
	return conversations.Owner{Person: token.Subject, Area: token.Area}, nil
}

// refusal returns the error of the contract for one of the domain. Every other error stays as it is.
func refusal(err error) error {
	switch {
	case errors.Is(err, conversations.ErrUnknown):
		return Catalogue.New("invalid.not_found", problem.WithCause(err))
	case errors.Is(err, conversations.ErrFull):
		return Catalogue.New("conflict.turns", problem.WithCause(err))
	case errors.Is(err, line.ErrFull):
		return Catalogue.New("unavailable.overloaded", problem.WithCause(err))
	case errors.Is(err, context.Canceled):
		// Nobody waits for the answer any more. That is no defect of the unit.
		if _, known := problem.As(err); !known {
			return Catalogue.New("unavailable.deadline", problem.WithCause(err))
		}
	}
	return err
}
