// What K14 says about halts.

package checks

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	haltContract = "k14.halt.v1"
	// observing bounds how long a halt may last when its reason is gone: K14 notices that within seconds
	// and then observes for a minute, as the stand has set it.
	observing = 2 * time.Minute
)

// halt is a halt as every component sees it.
type halt struct {
	Scope  string `json:"scope"`
	Target string `json:"target"`
	Effect string `json:"effect"`
	State  string `json:"state"`
}

// halts returns what is halted at the moment.
func (c callers) halts(ctx context.Context) ([]halt, error) {
	calls, err := c.client(ctx, "k15", haltContract, nil)
	if err != nil {
		return nil, err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	var state struct {
		Halts []halt `json:"halts"`
	}
	_, err = calls.Call(ctx, "getState", client.Input{}, &state)
	return state.Halts, err
}

// released waits until nothing is halted any more. When K13 was away, K14 stops everything, and what acts
// on the world outside stays stopped for a while after its return (K14 LLD 3.5).
func (c callers) released(ctx context.Context) error {
	return until(ctx, observing, func() error {
		found, err := c.halts(ctx)
		if err == nil && len(found) > 0 {
			err = fmt.Errorf("there are still halts: %+v", found)
		}
		return err
	})
}
