// The catalogues of K03: what data can be used for, and its classes (K03 LLD 6; contract
// k03.catalogues.v1). An installation can have more of them than the product ships, so a component asks
// K03 and has no copy of its own.

package decision

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

const (
	cataloguesPurpose = "system.catalogues"
	// cataloguesAge is how long the catalogues are used before K03 has to confirm them.
	cataloguesAge = time.Minute
)

// Catalogues are the data classes and purposes of the installation.
type Catalogues struct {
	Version string `json:"version"`
	// DataClasses are in order from the lowest to the highest.
	DataClasses []DataClass `json:"data_classes"`
	Purposes    []Purpose   `json:"purposes"`
}

// DataClass is a class of data.
type DataClass struct {
	ID   string `json:"id"`
	Rank int    `json:"rank"`
}

// Purpose is what data can be used for.
type Purpose struct {
	ID string `json:"id"`
	// DataClasses are those that the purpose allows.
	DataClasses   []string `json:"data_classes"`
	AgentsAllowed bool     `json:"agents_allowed"`
}

// Purpose returns a purpose by its ID. The purposes of components on their own account, system.*, are
// none, because no person and no agent can have them.
func (c Catalogues) Purpose(id string) (Purpose, bool) {
	index := slices.IndexFunc(c.Purposes, func(purpose Purpose) bool { return purpose.ID == id })
	if index < 0 {
		return Purpose{}, false
	}
	return c.Purposes[index], true
}

// held are the catalogues as K03 gave them last.
type held struct {
	mu         sync.Mutex
	catalogues Catalogues
	tag        string
	confirmed  time.Time
}

// Catalogues returns the catalogues in force. The component asks for them on its own account. When K03
// does not confirm them after a minute, nobody knows whether they still hold, and the error comes back.
func (c *Client) Catalogues(ctx context.Context) (Catalogues, error) {
	c.held.mu.Lock()
	defer c.held.mu.Unlock()
	now := c.now()
	if !c.held.confirmed.IsZero() && now.Sub(c.held.confirmed) < cataloguesAge {
		return c.held.catalogues, nil
	}
	call, inRun := callctx.From(ctx)
	if !inRun {
		call = callctx.NewCall(cataloguesPurpose)
	}
	call.Purpose, call.Token = cataloguesPurpose, nil
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	header := http.Header{}
	if c.held.tag != "" {
		header.Set("If-None-Match", c.held.tag)
	}
	var found Catalogues
	output, err := c.calls.Call(ctx, "getCatalogues", client.Input{Header: header}, &found)
	switch {
	case err != nil:
		return Catalogues{}, err
	case output.Status != http.StatusNotModified:
		c.held.catalogues, c.held.tag = found, output.Header.Get("ETag")
	case c.held.tag == "":
		return Catalogues{}, c.catalogue.New("internal.bad_response",
			problem.WithCause(errors.New("k03 says that catalogues it never gave are unchanged")))
	}
	c.held.confirmed = now
	return c.held.catalogues, nil
}
