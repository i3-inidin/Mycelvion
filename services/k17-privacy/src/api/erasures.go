// What a holder asks because its database can have come back from a backup: which erasures it has to carry out again,
// and whether it may still act on a request (K17 LLD 3.6).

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

// asHolder returns the holder that calls, in its work on the requests of people. It is the unit whose name is the
// number of the component. No other unit of the component speaks for it: a connector of K09 could otherwise confirm
// an erasure that K09 has not done, and learn who had one.
func asHolder(request *server.Request) (holders.Holder, error) {
	if err := forHolders(request); err != nil {
		return holders.Holder{}, err
	}
	holder, found := holders.Find(request.Call.Caller)
	if !found || holder.Component != request.Call.Caller {
		return holders.Holder{}, refusal(requests.ErrHolder)
	}
	return holder, nil
}

// check says whether a holder may still act on a request that its database has.
func (d dataRequests) check(ctx context.Context, request *server.Request) (*server.Answer, error) {
	holder, err := asHolder(request)
	if err != nil {
		return nil, err
	}
	wanted, err := d.docket.Wanted(ctx, wire.ID(request.Path["request"]), holder.Component)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, struct {
		Wanted bool `json:"wanted"`
	}{wanted}), nil
}

// erasures names to a holder the erasures that it has confirmed itself. Its certificate says who it is, so none can
// ask for another one.
func (d dataRequests) erasures(ctx context.Context, request *server.Request) (*server.Answer, error) {
	holder, err := asHolder(request)
	if err != nil {
		return nil, err
	}
	since, err := wire.ParseTimestamp(request.Query.Get("since"))
	if err != nil {
		return nil, Catalogue.New("invalid.request",
			problem.WithDetail("since is no time"), problem.WithCause(err))
	}
	page, next, err := d.docket.Erasures(ctx, holder.Component, since.Time, wire.ID(request.Query.Get("after")))
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, struct {
		Erasures []requests.Erased `json:"erasures"`
		Next     wire.ID           `json:"next,omitzero"`
	}{append([]requests.Erased{}, page...), next}), nil
}
