// The operations of the directory: facts for decisions, and what was cut off (K02 LLD 3.5 and 6.4; operations
// getFacts and listRevocations).

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// Revocations reads what was cut off.
type Revocations interface {
	// Since returns the entries since a time, and until when they are complete.
	Since(ctx context.Context, since time.Time) ([]directory.CutOff, time.Time, error)
}

// Directory returns the handlers of the directory's operations.
func Directory(facts Facts, revocations Revocations) server.Handlers {
	return server.Handlers{
		"getFacts": facts.answer,
		"listRevocations": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			return listRevocations(ctx, revocations, request)
		},
	}
}

// revocation is an entry of the list (RevocationList in the contract).
type revocation struct {
	Kind          string         `json:"kind"`
	ID            string         `json:"id"`
	RevokedBefore wire.Timestamp `json:"revoked_before"`
}

// listRevocations answers listRevocations.
func listRevocations(
	ctx context.Context, revocations Revocations, request *server.Request,
) (*server.Answer, error) {
	since, err := wire.ParseTimestamp(request.Query.Get("since"))
	if err != nil {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("since is not a time in UTC"))
	}
	cuts, until, err := revocations.Since(ctx, since.Time)
	if err != nil {
		return nil, err
	}
	entries := make([]revocation, len(cuts))
	for index, cut := range cuts {
		entries[index] = revocation{Kind: cut.Kind, ID: cut.ID, RevokedBefore: wire.At(cut.RevokedBefore)}
	}
	return server.JSON(http.StatusOK, map[string]any{"until": wire.At(until), "entries": entries}), nil
}
