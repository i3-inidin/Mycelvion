// What people think of the answers they have got (K05 LLD 4).

package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

// Rateable has the answers in open conversations.
type Rateable interface {
	// Rated returns an answer to a question of its owner, or conversations.ErrUnknown.
	Rated(ctx context.Context, owner conversations.Owner, answer wire.ID) (rating.Rated, error)
	// Announce tells other components that an answer was rated, and how.
	Announce(ctx context.Context, given rating.Rating) error
}

// Learner is K12. A rating counts as soon as K12 has taken it.
type Learner interface {
	Learn(ctx context.Context, rated rating.Rated, given rating.Rating) error
}

// Ratings returns the handler of the operation with which people rate answers.
func Ratings(kept Rateable, learner Learner, log *slog.Logger) server.Handlers {
	with := &ratingHandler{kept, learner, log}
	return server.Handlers{"giveFeedback": with.take}
}

// ratingHandler answers giveFeedback.
type ratingHandler struct {
	kept    Rateable
	learner Learner
	log     *slog.Logger
}

// take answers giveFeedback.
func (h *ratingHandler) take(ctx context.Context, request *server.Request) (*server.Answer, error) {
	owner, err := ownerOf(request)
	if err != nil {
		return nil, err
	}
	var wish struct {
		Class      string `json:"class"`
		Correction string `json:"correction"`
	}
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	given := rating.Rating{Answer: wire.ID(request.Path["answer"]), Class: wish.Class, Correction: wish.Correction}
	rated, err := h.kept.Rated(ctx, owner, given.Answer)
	if err != nil {
		return nil, refusal(err)
	}
	if err := h.learner.Learn(ctx, rated, given); err != nil {
		return nil, err
	}
	if err := h.kept.Announce(ctx, given); err != nil {
		// K12 has the rating, so it counts, and the person must not give it again. What is missing is the
		// event for those who count ratings.
		h.log.Error("K12 has taken a rating, but there is no event for it", "run", rated.Run, "error", err)
	}
	return server.Empty(http.StatusAccepted), nil
}
