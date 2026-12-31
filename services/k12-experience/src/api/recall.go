// Recalling what is remembered for a run (K12 LLD 3.2).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

// recall returns what applies to a run. When K18 does not open the personal store, the answer says so for
// every level of it; whoever asked goes on without them and tells the person.
func (m Memory) recall(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var question entries.Question
	if err := read(request, &question); err != nil {
		return nil, err
	}
	found := entries.Recall{Entries: []entries.Entry{}}
	if shared := question.Shared(); len(shared) > 0 {
		found.Without(shared, Catalogue.New("unavailable.not_built").Code)
	}
	if levels := question.Personal(); len(levels) > 0 {
		person, err := m.enter(ctx, request, "personal.read")
		if err != nil {
			return nil, err
		}
		all, err := m.Stores.Entries(ctx, person)
		if closed, known := problem.As(err); known && closed.Class == problem.Halted {
			found.Without(levels, closed.Code)
		} else if err != nil {
			return nil, err
		}
		found.Entries = question.Applying(all)
	}
	found.Answer(question)
	return server.JSON(http.StatusOK, found), nil
}
