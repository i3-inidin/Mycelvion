// Operations on rule documents. Nobody can propose, approve or try one yet.

package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Library has the rule documents; rulebook.Library does.
type Library interface {
	InForce(ctx context.Context) ([]rulebook.Document, error)
	Read(ctx context.Context, area wire.Area) ([]rulebook.Document, error)
	Version(ctx context.Context, area wire.Area, id string, version int) (rulebook.Document, error)
}

// Rules returns the handlers of the operations on rule documents.
func Rules(library Library) server.Handlers {
	return server.Handlers{
		"listRuleDocuments": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			var found []rulebook.Document
			var err error
			if person := request.Call.Token; person != nil {
				found, err = library.Read(ctx, person.Area)
			} else {
				found, err = library.InForce(ctx)
			}
			if err != nil {
				return nil, refusal(err)
			}
			listed := make([]ruleDocument, len(found))
			for index, each := range found {
				each.Tests = nil
				listed[index] = describeRule(each)
			}
			return server.JSON(http.StatusOK, listed), nil
		},
		"getRuleDocument": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			version, err := strconv.Atoi(request.Path["version"])
			if err != nil {
				return nil, Catalogue.New("invalid.request", problem.WithCause(err))
			}
			found, err := library.Version(ctx, request.Call.Token.Area, request.Path["rule"], version)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, describeRule(found)), nil
		},
	}
}

// ruleDocument is a version of a rule document in an answer.
type ruleDocument struct {
	Content   rulebook.Content  `json:"content"`
	Version   int               `json:"version"`
	State     rulebook.State    `json:"state"`
	Hash      wire.Hash         `json:"hash"`
	Signature jose.SignatureSet `json:"signature"`
	Changed   wire.Timestamp    `json:"changed"`
	Evidence  wire.EvidenceRef  `json:"evidence"`
}

// describeRule returns a version as the answer has it.
func describeRule(about rulebook.Document) ruleDocument {
	return ruleDocument{
		Content: about.Content, Version: about.Version, State: about.State, Hash: about.Hash,
		Signature: about.Signature, Changed: wire.At(about.Changed), Evidence: about.Evidence,
	}
}
