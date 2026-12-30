// Reading entries (K13 LLD 5.1).

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// standardLimit is the number of entries a search returns when the caller names none.
const standardLimit = 100

// storedEntry is an entry with its place (StoredEntry in the contract).
type storedEntry struct {
	Epoch    uint64    `json:"epoch"`
	Sequence uint64    `json:"sequence"`
	Leaf     wire.Hash `json:"leaf"`
	entry.Entry
}

// getEntry returns an entry that the caller has written.
func (a *API) getEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	source, err := a.sourceFor(request.Call)
	if err != nil {
		return nil, err
	}
	asked := &parameters{request: request}
	sequence := asked.number("sequence", 0)
	if err := a.settled(asked); err != nil {
		return nil, err
	}
	found, err := a.chain.Entry(ctx, sequence)
	if err == nil && found.Entry.Source != source {
		err = fmt.Errorf("entry of %s: %w", found.Entry.Source, chain.ErrNotFound)
	}
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, a.stored(found)), nil
}

// searchEntries returns the entries of a run that the caller has written.
func (a *API) searchEntries(ctx context.Context, request *server.Request) (*server.Answer, error) {
	source, err := a.sourceFor(request.Call)
	if err != nil {
		return nil, err
	}
	asked := &parameters{request: request}
	query := chain.Query{
		Source: source, Run: wire.ID(asked.text("run")), Type: asked.text("type"), Area: wire.Area(asked.text("area")),
		From: asked.time("from"), To: asked.time("to"), Limit: asked.number("limit", standardLimit),
	}
	if asked.text("after") != "" {
		query.First = asked.number("after", 0) + 1
	}
	if query.Run == "" {
		asked.refuse("run", errors.New("a component can only search within a run"))
	}
	if err := a.settled(asked); err != nil {
		return nil, err
	}
	found, more, err := a.chain.Search(ctx, query)
	if err != nil {
		return nil, explain(err)
	}
	var page struct {
		Entries []storedEntry `json:"entries"`
		Next    *uint64       `json:"next_after,omitzero"`
	}
	for _, each := range found {
		page.Entries = append(page.Entries, a.stored(each))
	}
	if more {
		page.Next = &found[len(found)-1].Sequence
	}
	return server.JSON(http.StatusOK, page), nil
}

// stored returns an entry in the form of the contract, without its personal parts: only audit packages
// have them.
func (a *API) stored(found chain.Placed) storedEntry {
	shown := found.Entry
	shown.PersonalParts = nil
	return storedEntry{a.epoch, found.Sequence, found.Leaf, shown}
}

// sourceFor returns whose entries a caller may read: a component its own. What people may read is
// decided by K03, which K13 does not ask yet.
func (a *API) sourceFor(call callctx.Call) (string, error) {
	if call.Token != nil {
		return "", Catalogue.New("unavailable.not_built", problem.WithDetail("reading with the rights of a person"))
	}
	return a.callerOf(call).Source, nil
}

// settled returns the first fault in the parameters of a request, or an error when it asks for an
// epoch that does not exist.
func (a *API) settled(asked *parameters) error {
	epoch := asked.number("epoch", a.epoch)
	if asked.fault != nil {
		return asked.fault
	}
	if epoch != a.epoch {
		return Catalogue.New("invalid.not_found", problem.WithDetail("epoch "+strconv.FormatUint(epoch, 10)))
	}
	return nil
}

// parameters reads path and query of a request and keeps the first fault. They match the contract;
// what still cannot be read is beyond every range.
type parameters struct {
	request *server.Request
	fault   error
}

// text returns a parameter, or an empty text.
func (p *parameters) text(name string) string {
	if value, inPath := p.request.Path[name]; inPath {
		return value
	}
	return p.request.Query.Get(name)
}

// number returns a whole number, or a standard value when the caller names none.
func (p *parameters) number(name string, standard uint64) uint64 {
	text := p.text(name)
	if text == "" {
		return standard
	}
	value, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		p.refuse(name, err)
	}
	return value
}

// time returns a time, or the zero time when the caller names none.
func (p *parameters) time(name string) wire.Timestamp {
	text := p.text(name)
	if text == "" {
		return wire.Timestamp{}
	}
	value, err := wire.ParseTimestamp(text)
	if err != nil {
		p.refuse(name, err)
	}
	return value
}

// refuse notes that a parameter cannot be used.
func (p *parameters) refuse(name string, reason error) {
	if p.fault == nil {
		p.fault = Catalogue.New("invalid.request", problem.WithDetail(name), problem.WithCause(reason))
	}
}
