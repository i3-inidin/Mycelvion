// The operations for deletions: the log for whoever holds something derived, and erasures for K17 (K09 LLD
// 3.4).

package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/erasure"
)

// deletionPage is how many deletions an answer has when nobody asks for another number.
const deletionPage = 500

// Log is where the deletions are kept.
type Log interface {
	Read(ctx context.Context, work func(ctx context.Context) error) error
	// Once carries out a request with an Idempotency-Key one time.
	Once(ctx context.Context, request *server.Request,
		work func(ctx context.Context) (*server.Answer, error)) (*server.Answer, error)

	// Watermark returns the number of the last deletion.
	Watermark(ctx context.Context) (int64, error)
	// Deletions returns the next deletions after a number, in their order.
	Deletions(ctx context.Context, after int64, limit int) ([]knowledge.Deletion, error)
}

// deleter answers the operations.
type deleter struct {
	log     Log
	service *erasure.Service
}

// Deletions returns the handlers for deletions.
func Deletions(log Log, service *erasure.Service) server.Handlers {
	made := &deleter{log, service}
	return server.Handlers{"listDeletions": made.listDeletions, "erase": made.erase}
}

// deletion is a deletion as other components see it.
type deletion struct {
	Object     wire.ID          `json:"object"`
	Sequence   int64            `json:"sequence"`
	Reason     knowledge.Reason `json:"reason"`
	Deleted    wire.Timestamp   `json:"deleted"`
	Statements []wire.ID        `json:"statements,omitempty"`
	Evidence   wire.EvidenceRef `json:"evidence"`
}

// shown returns deletions as other components see them.
func shown(deletions []knowledge.Deletion) []deletion {
	all := make([]deletion, len(deletions))
	for index, each := range deletions {
		all[index] = deletion{
			each.Object, each.Sequence, each.Reason, wire.At(each.Time), each.Statements, each.Evidence,
		}
	}
	return all
}

// listDeletions returns the next deletions after a number. List and watermark are of the same moment.
func (d *deleter) listDeletions(ctx context.Context, request *server.Request) (*server.Answer, error) {
	after, err := number(request.Query, "after", 0)
	if err != nil {
		return nil, err
	}
	limit, err := number(request.Query, "limit", deletionPage)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Deletions []deletion `json:"deletions"`
		Watermark int64      `json:"watermark"`
	}
	err = d.log.Read(ctx, func(ctx context.Context) error {
		found, err := d.log.Deletions(ctx, int64(after), limit)
		if err != nil {
			return err
		}
		answer.Deletions = shown(found)
		answer.Watermark, err = d.log.Watermark(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, answer), nil
}

// erase erases objects for K17.
func (d *deleter) erase(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Objects []wire.ID `json:"objects"`
		Request wire.ID   `json:"request"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return d.log.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
		result, err := d.service.Erase(ctx, request.Call.Token.Area, wanted.Objects, wanted.Request)
		if err != nil {
			return nil, err
		}
		return server.JSON(http.StatusAccepted, struct {
			Erased  []deletion `json:"erased"`
			Unknown []wire.ID  `json:"unknown"`
		}{shown(result.Erased), result.Unknown}), nil
	})
}

// number returns a parameter of the query, or the standard when it is missing.
func number(query url.Values, name string, standard int) (int, error) {
	text := query.Get(name)
	if text == "" {
		return standard, nil
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0, Catalogue.New("invalid.request", problem.WithDetail(name+": "+err.Error()))
	}
	return value, nil
}
