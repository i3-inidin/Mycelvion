// Tests of a rating whose event cannot be stored.

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

// broken has every answer, but no event can be stored. It is also a K12 that takes every rating.
type broken struct{ taken []rating.Rating }

func (*broken) Rated(context.Context, conversations.Owner, wire.ID) (rating.Rated, error) {
	return rating.Rated{Run: "r1"}, nil
}

func (*broken) Announce(context.Context, rating.Rating) error { return errors.New("no database") }

func (b *broken) Learn(_ context.Context, _ rating.Rated, given rating.Rating) error {
	b.taken = append(b.taken, given)
	return nil
}

// K12 has the rating, so the person must not give it again. The administrators learn what is missing.
func TestARatingWithoutAnEventCounts(t *testing.T) {
	var written strings.Builder
	kept := &broken{}
	handler := api.Ratings(kept, kept, slog.New(slog.NewTextHandler(&written, nil)))["giveFeedback"]
	answer, err := handler(t.Context(), &server.Request{
		Call: callctx.Call{Token: &callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41"}},
		Path: map[string]string{"answer": "a1"}, Body: []byte(`{"class": "helpful"}`),
	})
	if err != nil || answer.Status != http.StatusAccepted || len(kept.taken) != 1 {
		t.Errorf("the rating gets %+v, %v; K12 has %+v", answer, err, kept.taken)
	}
	if line := written.String(); !strings.Contains(line, "level=ERROR") || !strings.Contains(line, "no database") {
		t.Errorf("the log has %q", line)
	}
}
