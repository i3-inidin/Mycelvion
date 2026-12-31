// What K17 gets for a person who wants to know everything about them (K05 LLD 3.3).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

// Exporter returns one conversation after the other of the person of an access request.
type Exporter interface {
	Export(ctx context.Context, request *server.Request) (conversations.Export, error)
}

// conversationExport is ConversationExport in the contract. It is empty when there is no conversation left.
type conversationExport struct {
	Conversation *conversationWithTurns `json:"conversation,omitzero"`
	Closed       wire.Timestamp         `json:"closed,omitzero"`
	Next         wire.ID                `json:"next,omitzero"`
}

// Exports returns the handler of exportConversations.
func Exports(from Exporter) server.Handlers {
	return server.Handlers{
		"exportConversations": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := from.Export(ctx, request)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, exported(found)), nil
		},
	}
}

// exported returns a conversation as the contract has it.
func exported(found conversations.Export) conversationExport {
	made := conversationExport{}
	if found.Conversation.ID == "" {
		return made
	}
	with := withTurns(found.Conversation, found.Turns)
	made.Conversation = &with
	if !found.Conversation.Closed.IsZero() {
		made.Closed = wire.At(found.Conversation.Closed)
	}
	if found.More {
		made.Next = found.Conversation.ID
	}
	return made
}
