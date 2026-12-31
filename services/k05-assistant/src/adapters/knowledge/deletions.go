// What K09 has deleted: its deletion log, and its events about statements (I-09, K05 LLD 3.4).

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
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

const (
	// DeletionPurpose is that of every question for the deletion log.
	DeletionPurpose = "system.deletions"
	// Derivatives is the subject that names statements that are not valid any more.
	Derivatives = "mycelvion.k09.derivatives"
	// page is how many deletions K05 asks for at once, and logTime how long it waits for them.
	page    = 1000
	logTime = 10 * time.Second
)

//go:embed generated/k09.events.v1.json
var eventsText []byte

// Events is the contract of the events that K05 follows.
var Events = contract.MustLoad(eventsText)

// Log is the deletion log of K09. It implements deletions.Log.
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
		part.Gone = append(append(part.Gone, each.Object), each.Statements...)
		part.Last = each.Sequence
	}
	return part, nil
}

// FollowStatements notes every statement that is not valid any more, as soon as K09 says so. When such an event
// is lost, the deletion log still names the statement.
func FollowStatements(bus *events.Bus, note func(ctx context.Context, statement wire.ID) error) error {
	return bus.Follow(Events, Derivatives, func(ctx context.Context, event events.Event) error {
		var gone struct {
			Derivative wire.ID `json:"derivative"`
			Kind       string  `json:"kind"`
		}
		// No answer cites a derivative of another kind, such as a vector.
		if err := event.Decode(&gone); err != nil || gone.Kind != "statement" {
			return err
		}
		return note(ctx, gone.Derivative)
	})
}
