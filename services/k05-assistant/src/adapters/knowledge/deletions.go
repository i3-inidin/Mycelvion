// What nobody can cite any more: the deletion log of K09, its events about statements, and its word on what
// answers cite (I-09, K05 LLD 3.4).

package knowledge

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

const (
	// DeletionPurpose is that of every question for the deletion log, and about what can still be cited.
	DeletionPurpose = "system.deletions"
	// Derivatives is the subject that names statements that have ended with a deleted original.
	Derivatives = "mycelvion.k09.derivatives"
	// Statements is the subject that names every change of a statement.
	Statements = "mycelvion.k09.statements"
	// page is how many deletions K05 asks for at once, and logTime how long it waits for an answer.
	page    = 1000
	logTime = 10 * time.Second
)

//go:embed generated/k09.events.v1.json
var eventsText []byte

// Events is the contract of the events that K05 follows.
var Events = contract.MustLoad(eventsText)

// The states of something that answers cite.
const (
	inForce = "in_force"
	ended   = "ended"
	deleted = "deleted"
	unknown = "unknown"
)

// Log is the deletion log of K09. It implements deletions.Log and deletions.Library.
type Log struct{ calls *client.Client }

// NewLog returns the deletion log behind a client for Provider.
func NewLog(calls *client.Client) *Log { return &Log{calls} }

// After implements deletions.Log.
func (l *Log) After(ctx context.Context, number int64) (deletions.Part, error) {
	ctx, cancel := context.WithTimeout(ctx, logTime)
	defer cancel()
	var found struct {
		Deletions []struct {
			Object     wire.ID   `json:"object"`
			Statements []wire.ID `json:"statements"`
			Sequence   int64     `json:"sequence"`
		} `json:"deletions"`
		Watermark int64 `json:"watermark"`
	}
	input := client.Input{Query: url.Values{
		"after": {strconv.FormatInt(number, 10)}, "limit": {strconv.Itoa(page)},
	}}
	if _, err := l.calls.Call(ctx, "listDeletions", input, &found); err != nil {
		return deletions.Part{}, err
	}
	part := deletions.Part{Last: number, End: found.Watermark}
	for _, each := range found.Deletions {
		if each.Sequence <= part.Last {
			// Whoever goes on from there would never reach the end.
			return deletions.Part{}, fmt.Errorf("K09 lists deletion %d after number %d", each.Sequence, part.Last)
		}
		for _, source := range append(each.Statements, each.Object) {
			part.Gone = append(part.Gone, deletions.Loss{Source: source, Reason: deletions.SourceDeleted})
		}
		part.Last = each.Sequence
	}
	return part, nil
}

// Standing implements deletions.Library. K09 has to say something about each of them, and something that K05
// understands. Otherwise nobody knows what is still in force.
func (l *Log) Standing(ctx context.Context, cited []wire.ID) (deletions.Standing, error) {
	ctx, cancel := context.WithTimeout(ctx, logTime)
	defer cancel()
	var found struct {
		References []struct {
			ID    wire.ID `json:"id"`
			State string  `json:"state"`
		} `json:"references"`
	}
	input := client.Input{Body: map[string]any{"references": cited}}
	if _, err := l.calls.Call(ctx, "checkReferences", input, &found); err != nil {
		return deletions.Standing{}, err
	}
	open := make(map[wire.ID]bool, len(cited))
	for _, each := range cited {
		open[each] = true
	}
	var standing deletions.Standing
	for _, each := range found.References {
		if !open[each.ID] {
			return deletions.Standing{}, fmt.Errorf("K09 answers about %s twice, or without a question", each.ID)
		}
		delete(open, each.ID)
		switch each.State {
		case inForce:
		case ended:
			loss := deletions.Loss{Source: each.ID, Reason: deletions.StatementEnded}
			standing.Lost = append(standing.Lost, loss)
		case deleted:
			loss := deletions.Loss{Source: each.ID, Reason: deletions.SourceDeleted}
			standing.Lost = append(standing.Lost, loss)
		case unknown:
			standing.Unknown = append(standing.Unknown, each.ID)
		default:
			return deletions.Standing{}, fmt.Errorf("K09 says that %s is %q", each.ID, each.State)
		}
	}
	if len(open) > 0 {
		return deletions.Standing{}, fmt.Errorf("K09 says nothing about %d of %d references", len(open), len(cited))
	}
	return standing, nil
}

// FollowStatements notes every statement that is not in force any more, as soon as K09 says so. When such an
// event is lost, the comparison finds the statement, and the deletion log names it if it has ended with an
// original.
func FollowStatements(bus *events.Bus, note func(ctx context.Context, gone ...deletions.Loss) error) error {
	err := bus.Follow(Events, Derivatives, func(ctx context.Context, event events.Event) error {
		var gone struct {
			Derivative wire.ID `json:"derivative"`
			Kind       string  `json:"kind"`
		}
		// No answer cites a derivative of another kind, such as a vector.
		if err := event.Decode(&gone); err != nil || gone.Kind != "statement" {
			return err
		}
		return note(ctx, deletions.Loss{Source: gone.Derivative, Reason: deletions.SourceDeleted})
	})
	if err != nil {
		return err
	}
	return bus.Follow(Events, Statements, func(ctx context.Context, event events.Event) error {
		var changed struct {
			Statement wire.ID        `json:"statement"`
			Status    answers.Status `json:"status"`
		}
		if err := event.Decode(&changed); err != nil || changed.Status.Carries() {
			return err
		}
		return note(ctx, deletions.Loss{Source: changed.Statement, Reason: deletions.StatementEnded})
	})
}
