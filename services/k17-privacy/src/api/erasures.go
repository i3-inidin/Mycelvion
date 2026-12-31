// What a holder has to carry out again when its database came back from a backup (K17 LLD 3.6).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// erasures names to a holder the erasures that it has confirmed itself. Its certificate says who it is, so none can
// ask for another one.
func (d dataRequests) erasures(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forHolders(request); err != nil {
		return nil, err
	}
	holder, found := holders.Find(request.Call.Caller)
	if !found {
		return nil, refusal(requests.ErrHolder)
	}
	since, err := wire.ParseTimestamp(request.Query.Get("since"))
	if err != nil {
		return nil, Catalogue.New("invalid.request",
			problem.WithDetail("since is no time"), problem.WithCause(err))
	}
	page, next, err := d.docket.Erasures(ctx, holder.Component, since.Time, wire.ID(request.Query.Get("after")))
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, struct {
		Erasures []requests.Erased `json:"erasures"`
		Next     wire.ID           `json:"next,omitzero"`
	}{append([]requests.Erased{}, page...), next}), nil
}
