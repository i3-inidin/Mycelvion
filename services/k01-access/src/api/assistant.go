// Conversations with the assistant K05 (K01 LLD part 4, 1.1).

package api

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

const (
	// webChannel is the channel of the web application at K05.
	webChannel = "web"
	// patience is how long a question may wait at K05 until its answer is begun.
	patience = 3 * time.Minute
	// silence is how long nothing may come from K05 after that. It gives a sign of life every 5 seconds.
	silence = 15 * time.Second
	// signOfLife is the pause between two such signs from K01.
	signOfLife = 5 * time.Second
	// lastEvent is the event that has the whole answer.
	lastEvent = "done"
)

// errComplete ends a stream of K05 after its last event.
var errComplete = errors.New("the answer is complete")

// AssistantProvider describes K05.
func AssistantProvider(address string) client.Provider {
	return client.Provider{Workload: "k05", Address: address, Contract: Assistant, Timeout: patience}
}

// assistantWay answers the operations with which people talk to the assistant.
type assistantWay struct {
	calls *client.Client
}

// handlers returns the handlers of these operations. Most of them have the same name and form at K05.
func (w *assistantWay) handlers() server.Handlers {
	handlers := server.Handlers{"startConversation": w.start, "ask": w.ask}
	for _, same := range []string{"listConversations", "getConversation", "deleteConversation", "giveFeedback"} {
		handlers[same] = w.to(same).pass
	}
	return handlers
}

// to returns the way to an operation of K05.
func (w *assistantWay) to(operation string) way {
	return way{calls: w.calls, component: "k05", operation: operation}
}

// start answers startConversation. The channel is what K01 knows, whatever the request says about it.
func (w *assistantWay) start(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var begun struct {
		Channel  string `json:"channel"`
		Language string `json:"language,omitzero"`
	}
	if len(request.Body) > 0 {
		if err := request.Decode(&begun); err != nil {
			return nil, err
		}
	}
	begun.Channel = webChannel
	return w.to("startConversation").send(ctx, client.Input{Body: begun})
}

// ask answers the operation of the same name. K05 always sends a stream, because it says that it is still at
// work, which a long answer in one piece does not. Who has not asked for a stream gets its last event.
func (w *assistantWay) ask(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		Question string   `json:"question"`
		Spaces   []string `json:"spaces,omitzero"`
		Stream   bool     `json:"stream"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	streamed := asked.Stream
	asked.Stream = true
	input := client.Input{Path: request.Path, Body: asked}
	if streamed {
		return server.Stream(func(events *server.Events) error {
			events.StayAlive(signOfLife)
			return w.listen(events.Context(), input, func(name string, data []byte) error {
				return events.Send(name, jsontext.Value(data))
			})
		}), nil
	}
	var whole []byte
	err := w.listen(ctx, input, func(name string, data []byte) error {
		if name == lastEvent {
			whole = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &server.Answer{Status: http.StatusOK, Raw: whole, MediaType: "application/json"}, nil
}

// listen hands on what K05 says about a question until the answer is complete. After an error nothing of it
// counts.
func (w *assistantWay) listen(
	ctx context.Context, input client.Input, onEvent func(name string, data []byte) error,
) error {
	const operation = "ask"
	err := w.calls.Watch(ctx, operation, input, silence, func(name string, data []byte) error {
		if err := onEvent(name, data); err != nil {
			return err
		}
		if name == lastEvent {
			return errComplete
		}
		return nil
	})
	if errors.Is(err, errComplete) {
		return nil
	}
	return w.to(operation).refusal(err)
}
