// How the installation is set up: the fact sheet for everybody, and the records of processing for data
// protection and the review role (K17 LLD 4.2).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/facts"
)

// readPrivacy is the action of K03 to see how data is processed.
const readPrivacy = "privacy.read"

// Sheets keeps the fact sheet; postgres.Facts does.
type Sheets interface {
	// Sheet returns the fact sheet as it reads now.
	Sheet(ctx context.Context) (facts.Published, error)
}

// transparency answers the operations about the configuration.
type transparency struct {
	sheets Sheets
	rights Rights
}

// Transparency returns the operations that say how the installation is set up.
func Transparency(sheets Sheets, rights Rights) server.Handlers {
	t := transparency{sheets, rights}
	return server.Handlers{"getFactSheet": t.sheet, "getRecords": t.records}
}

// sheet returns the fact sheet to anybody who is signed in.
func (t transparency) sheet(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := personally(request); err != nil {
		return nil, err
	}
	format := request.Query.Get("format")
	if format == "pdf" {
		return nil, Catalogue.New("unavailable.not_built", problem.WithDetail("the fact sheet as PDF"))
	}
	found, err := t.sheets.Sheet(ctx)
	if err != nil {
		return nil, err
	}
	if format == "json" {
		return server.JSON(http.StatusOK, found), nil
	}
	return &server.Answer{Status: http.StatusOK, Raw: found.Markdown(), MediaType: "text/markdown"}, nil
}

// records returns one record per purpose, as the fact sheet has them.
func (t transparency) records(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := personally(request); err != nil {
		return nil, err
	}
	if err := require(ctx, t.rights, request, readPrivacy); err != nil {
		return nil, err
	}
	found, err := t.sheets.Sheet(ctx)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found.Purposes), nil
}
