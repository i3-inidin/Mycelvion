// The operations for questions: passages, citations and originals (K09 LLD 4).

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

const (
	// reading and writing are the modes of a scope that K09 knows.
	reading = "read"
	writing = "write"
)

// forOriginals are the purposes for which somebody gets a whole original. For every other one passages
// are enough (4.3).
var forOriginals = []string{"answer-question", "act-on-behalf", "audit"}

// answerer answers the operations.
type answerer struct {
	service *retrieval.Service
}

// Questions returns the handlers for questions.
func Questions(service *retrieval.Service) server.Handlers {
	made := &answerer{service}
	return server.Handlers{
		"retrieve": made.retrieve, "getPassage": made.getPassage, "getOriginal": made.getOriginal,
	}
}

// retrieve answers a question.
func (a *answerer) retrieve(ctx context.Context, request *server.Request) (*server.Answer, error) {
	reader, err := readerOf(request.Call)
	if err != nil {
		return nil, err
	}
	question := retrieval.NewQuestion()
	if err := request.Decode(&question); err != nil {
		return nil, err
	}
	for _, space := range question.Spaces {
		if reader.Spaces != nil && !slices.Contains(reader.Spaces, space) {
			return nil, denied("the token does not lead into " + space)
		}
	}
	if question.MinStatus != "" && !question.MinStatus.InForce() {
		return nil, Catalogue.New("invalid.request",
			problem.WithDetail("min_status: questions find only statements in force"))
	}
	result, err := a.service.Search(ctx, reader, question)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, result), nil
}

// getPassage returns a passage again.
func (a *answerer) getPassage(ctx context.Context, request *server.Request) (*server.Answer, error) {
	reader, err := readerOf(request.Call)
	if err != nil {
		return nil, err
	}
	found, err := a.service.Passage(ctx, reader, wire.ID(request.Path["passage"]))
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}

// getOriginal returns the content of a revision.
func (a *answerer) getOriginal(ctx context.Context, request *server.Request) (*server.Answer, error) {
	reader, err := readerOf(request.Call)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(forOriginals, request.Call.Purpose) {
		return nil, denied("passages are enough for the purpose " + request.Call.Purpose)
	}
	revision, err := strconv.Atoi(request.Path["revision"])
	if err != nil {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("revision: "+err.Error()))
	}
	found, err := a.service.Original(ctx, reader, wire.ID(request.Path["object"]), revision)
	if err != nil {
		return nil, err
	}
	answer := &server.Answer{Status: http.StatusOK, Raw: found.Content, MediaType: "application/octet-stream"}
	return answer.WithHeader("Digest", string(found.Hash)).WithHeader("Mycelvion-Media-Type", found.MediaType), nil
}

// readerOf returns what the token of a person says about their questions. For an agent K09 would have to
// consume the step of its task plan, which is not built yet.
func readerOf(call callctx.Call) (retrieval.Reader, error) {
	if _, acts := call.Token.Agent(); acts {
		return retrieval.Reader{}, Catalogue.New("unavailable.not_built", problem.WithDetail("questions of agents"))
	}
	spaces, err := spacesOf(call.Token, reading)
	return retrieval.Reader{Area: call.Token.Area, Spaces: spaces}, err
}

// spacesOf returns the knowledge spaces to which a token is limited in a mode; nil means the whole area.
// K03 looks at the scope of a token only when an agent acts, so K09 does it for people.
func spacesOf(token *callctx.Token, mode string) (spaces []string, err error) {
	if token.HasScope(mode + ":knowledge") {
		return nil, nil
	}
	for entry := range strings.FieldsSeq(token.Scope) {
		if space, narrowed := strings.CutPrefix(entry, mode+":space/"); narrowed {
			spaces = append(spaces, space)
		}
	}
	if spaces == nil {
		return nil, denied("the token has no scope to " + mode + " knowledge")
	}
	return spaces, nil
}

// denied refuses a call. The reason is for the log; the caller learns only that it was refused.
func denied(reason string) error {
	return Catalogue.New("forbidden.denied", problem.WithCause(errors.New(reason)))
}
