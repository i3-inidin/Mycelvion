// Reading entries (K13 LLD 5.1).

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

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

// getEntry returns an entry of an epoch that the caller may see. Any other one is not there for them.
func (a *API) getEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	asked := &parameters{request: request}
	epoch, sequence := a.epochOf(asked), asked.number("sequence", 0)
	if asked.fault != nil {
		return nil, asked.fault
	}
	seen, err := a.viewOf(ctx, request.Call, "")
	if err != nil {
		return nil, err
	}
	found, err := a.chain.Entry(ctx, epoch, sequence)
	if err == nil && !seen.shows(found.Entry) {
		err = fmt.Errorf("entry %d is not for the caller: %w", sequence, chain.ErrNotFound)
	}
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, storedIn(epoch, found)), nil
}

// searchEntries returns the entries of an epoch that the caller asks for and may see.
func (a *API) searchEntries(ctx context.Context, request *server.Request) (*server.Answer, error) {
	asked := &parameters{request: request}
	epoch, query := a.epochOf(asked), chain.Query{
		Run: wire.ID(asked.text("run")), Type: asked.text("type"), Area: wire.Area(asked.text("area")),
		From: asked.time("from"), To: asked.time("to"), Limit: asked.number("limit", standardLimit),
	}
	if asked.text("after") != "" {
		query.First = asked.number("after", 0) + 1
	}
	if request.Call.Token == nil && query.Run == "" && (query.Type == "" || query.From.IsZero()) {
		asked.refuse("run", errors.New("a component searches within a run, or for one type since a time"))
	}
	if asked.fault != nil {
		return nil, asked.fault
	}
	seen, err := a.viewOf(ctx, request.Call, query.Area)
	if err != nil {
		return nil, err
	}
	query.Component, query.Area = seen.component, cmp.Or(seen.area, query.Area)
	found, more, err := a.chain.Search(ctx, epoch, query)
	if err != nil {
		return nil, explain(err)
	}
	var page struct {
		Epoch   uint64        `json:"epoch"`
		Entries []storedEntry `json:"entries"`
		Next    *uint64       `json:"next_after,omitzero"`
	}
	page.Epoch = epoch
	for _, each := range found {
		page.Entries = append(page.Entries, storedIn(epoch, each))
	}
	if more {
		page.Next = &found[len(found)-1].Sequence
	}
	return server.JSON(http.StatusOK, page), nil
}

// getBeginning returns when the chain of the installation began, which names nobody.
func (a *API) getBeginning(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	began, err := a.chain.Oldest(ctx)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, map[string]any{"time": began}), nil
}

// storedIn returns an entry of an epoch in the form of the contract, without its personal parts: only audit
// packages have them.
func storedIn(epoch uint64, found chain.Placed) storedEntry {
	shown := found.Entry
	shown.PersonalParts = nil
	return storedEntry{epoch, found.Sequence, found.Leaf, shown}
}

// epochOf returns the epoch that a request is about. Without a word about it that is the one of now.
func (a *API) epochOf(asked *parameters) uint64 {
	return asked.number("epoch", a.chain.Epoch())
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
