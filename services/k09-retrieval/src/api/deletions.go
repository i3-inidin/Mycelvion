// The operations for deletions: the log for whoever holds something derived, what of it can still be cited,
// and erasures for K17 with whose data they take (K09 LLD 3.4).

package api

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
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
	// Standings returns for each of these IDs whether it can still be cited.
	Standings(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Standing, error)
}

// deleter answers the operations.
type deleter struct {
	log     Log
	service *erasure.Service
}

// Deletions returns the handlers for deletions.
func Deletions(log Log, service *erasure.Service) server.Handlers {
	made := &deleter{log, service}
	return server.Handlers{
		"listDeletions": made.listDeletions, "checkReferences": made.checkReferences, "erase": made.erase,
		"listAffected": made.listAffected,
	}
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

// reference says whether something can still be cited.
type reference struct {
	ID    wire.ID            `json:"id"`
	State knowledge.Standing `json:"state"`
}

// checkReferences returns for each ID of a request whether it can still be cited, in the order of the request.
func (d *deleter) checkReferences(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		References []wire.ID `json:"references"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	found, err := d.log.Standings(ctx, asked.References)
	if err != nil {
		return nil, err
	}
	var answer struct {
		References []reference `json:"references"`
	}
	for _, each := range asked.References {
		answer.References = append(answer.References, reference{each, found[each]})
	}
	return server.JSON(http.StatusOK, answer), nil
}

// erase erases objects for K17.
func (d *deleter) erase(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Objects  []wire.ID        `json:"objects"`
		Request  wire.ID          `json:"request"`
		Decision wire.EvidenceRef `json:"decision"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return d.log.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
		result, err := d.service.Erase(ctx, erasure.Order{
			Area: request.Call.Token.Area, Objects: wanted.Objects, Request: wanted.Request, Decision: wanted.Decision,
		})
		if err != nil {
			return nil, err
		}
		return server.JSON(http.StatusAccepted, struct {
			Erased  []deletion `json:"erased"`
			Unknown []wire.ID  `json:"unknown"`
		}{shown(result.Erased), result.Unknown}), nil
	})
}

// affected has the people whose data goes with an object.
type affected struct {
	Object  wire.ID          `json:"object"`
	Persons []wire.Pseudonym `json:"persons"`
}

// listAffected says for K17 whose data an erasure would take.
func (d *deleter) listAffected(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		Objects []wire.ID `json:"objects"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	answer := struct {
		Affected []affected `json:"affected"`
		Gone     []wire.ID  `json:"gone"`
	}{}
	err := d.log.Read(ctx, func(ctx context.Context) error {
		persons, gone, err := d.service.Concerned(ctx, request.Call.Token.Area, asked.Objects)
		if err != nil {
			return err
		}
		for _, object := range slices.Sorted(maps.Keys(persons)) {
			answer.Affected = append(answer.Affected, affected{object, persons[object]})
		}
		answer.Gone = gone
		return nil
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, answer), nil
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
