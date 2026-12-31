// Package exports gets what holders have about the person of an access request, from the operations that
// the registry of the holders names (contract k17.holders.v1, K17 LLD 3).
package exports

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// timeout bounds the answer of a holder with one page.
const timeout = 10 * time.Second

// files has the contracts of the holders that hand over data.
//
//go:embed generated/*.json
var files embed.FS

// Contracts returns the contracts of the holders that this unit has, by their names.
func Contracts() (map[string]*contract.Contract, error) {
	names, err := fs.Glob(files, "generated/*.json")
	if err != nil {
		return nil, err
	}
	found := map[string]*contract.Contract{}
	for _, name := range names {
		text, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		made, err := contract.Load(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		found[made.Name] = made
	}
	return found, nil
}

// source is the export of one holder.
type source struct {
	calls     *client.Client
	operation string
}

// Exports gets the pages of the holders that hand over data.
type Exports struct {
	sources map[string]source
}

// New returns the exports that the registry names. The addresses are those of the components, and connect
// makes a client. An export without its contract here is an error at the start of the unit. Otherwise
// people would learn at the end of their request that nobody can fetch the data.
func New(
	registry []holders.Holder, addresses map[string]string, connect func(client.Provider) *client.Client,
) (*Exports, error) {
	contracts, err := Contracts()
	if err != nil {
		return nil, err
	}
	made := &Exports{map[string]source{}}
	for _, each := range registry {
		if each.Export == nil {
			continue
		}
		offered, known := contracts[each.Export.Contract]
		if known {
			_, known = offered.Operation(each.Export.Operation)
		}
		if !known {
			return nil, fmt.Errorf("this unit does not know the export of %s: %s in %s",
				each.Component, each.Export.Operation, each.Export.Contract)
		}
		made.sources[each.Component] = source{operation: each.Export.Operation, calls: connect(client.Provider{
			Workload: each.Component, Address: addresses[each.Component], Contract: offered,
			Failure: "halted.provider", Timeout: timeout,
		})}
	}
	return made, nil
}

// Fetch gets a page from a holder, on the account of K17: the holder knows the person from the event with
// which K17 has asked it.
func (e *Exports) Fetch(ctx context.Context, request wire.ID, holder, after string) (requests.Page, error) {
	from, known := e.sources[holder]
	if !known {
		return requests.Page{}, requests.ErrUnknown
	}
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, privacy.Purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	input := client.Input{Path: map[string]string{"request": string(request)}}
	if after != "" {
		input.Query = url.Values{"after": {after}}
	}
	var page struct {
		Next string `json:"next"`
	}
	answer, err := from.calls.Call(ctx, from.operation, input, &page)
	if received, answered := client.Received(err); answered && after != "" && received.HasReason("invalid.request") {
		return requests.Page{}, requests.ErrPlace
	}
	if err != nil {
		return requests.Page{}, err
	}
	return requests.Page{Content: answer.Body, Next: page.Next}, nil
}
