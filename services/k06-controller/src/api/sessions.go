// The operations about sessions. So far only a start that an operator feature forbids is refused.

package api

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// outward are the units that take requests from outside the organisation, and no others (K01 LLD
// parts 2 and 3). The sessions that they start are those of front agents.
var outward = []string{"k01-front", "k01-voice"}

// Offer says whether something that needs an operator feature may go on in an area.
type Offer interface {
	Check(area wire.Area) error
}

// sessions answers calls about sessions.
type sessions struct {
	front Offer
}

// Sessions returns the handlers for sessions. Front is the offer of front agents.
func Sessions(front Offer) server.Handlers {
	made := &sessions{front}
	return server.Handlers{"startSession": made.start}
}

// start checks what the unit can know before it reads the admission of the agent (K06 LLD 2, step 2).
// Without a token the area is that of the delegation, which the unit does not read yet.
func (s *sessions) start(_ context.Context, request *server.Request) (*server.Answer, error) {
	if token := request.Call.Token; token != nil && slices.Contains(outward, request.Call.Caller) {
		if err := s.front.Check(token.Area); err != nil {
			return nil, err
		}
	}
	return nil, Catalogue.New("unavailable.not_built")
}
