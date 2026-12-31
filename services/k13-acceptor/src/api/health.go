// What K13 says about itself when it is asked (K13 LLD 3.2). K14 asks when it hears no heartbeat.

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// health is Health in the contract.
type health struct {
	Acceptor string  `json:"acceptor"`
	Log      string  `json:"log"`
	Epoch    uint64  `json:"epoch,omitzero"`
	Size     *uint64 `json:"size,omitzero"`
}

// health says whether entries are taken from everybody. Index and log were written a few seconds before an answer
// that says so, and also before one about an epoch that nobody has confirmed. Without the first comparison of the
// two nobody knows the size, so it is absent then.
func (a *API) health(context.Context, *server.Request) (*server.Answer, error) {
	answer := health{Acceptor: "ready", Log: "ready"}
	if halt, _ := a.chain.Halted(); halt != nil {
		answer.Acceptor = "halted"
		if halt.Reason != chain.Unconfirmed {
			answer.Log = "degraded"
		}
	}
	if epoch, head := a.chain.Position(); head.Leaf != "" {
		answer.Epoch, answer.Size = epoch, &head.Size
	}
	return server.JSON(http.StatusOK, answer), nil
}
