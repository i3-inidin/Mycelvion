// Stand-ins of the holders that hand over what they have about a person.

package main

import (
	"context"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/exports"
)

// content is what each holder has about everybody, in the form of its contract.
var content = map[string]map[string]any{
	"k05": {}, "k12": {"records": []any{}, "personal_entries": 3}, "k16": {"records": []any{}},
	"k01": {"records": []any{}}, "k02": {"agents": []any{}}, "k09": {"records": []any{}},
	"k21": {"records": []any{}},
}

// shelves are the holders with an export. Each has two pages.
type shelves struct {
	addresses map[string]string
	// second is where the second page of every holder starts.
	second wire.ID

	mu      sync.Mutex
	asked   []string
	failure string
}

// startShelves starts every holder of the registry that has an export. Some of them can do more.
func startShelves(t *testing.T, kernel *trusttest.Kernel, more map[string]server.Handlers) *shelves {
	t.Helper()
	made := &shelves{addresses: map[string]string{}, second: wire.NewID()}
	contracts, err := exports.Contracts()
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range holders.All() {
		if each.Export == nil {
			continue
		}
		catalogue := servicetest.Catalogue(t, each.Component)
		handlers := server.Handlers{each.Export.Operation: made.answers(each.Component, catalogue)}
		maps.Copy(handlers, more[each.Component])
		made.addresses[each.Component] = kernel.Serve(each.Component, server.Settings{
			Catalogue: catalogue, Verifier: kernel.Issuer.Verifier(each.Component),
			Provided:  []server.Provided{{Contract: contracts[each.Export.Contract], Handlers: handlers}},
		})
	}
	return made
}

// answers returns the export of a holder and remembers who has asked for what.
func (h *shelves) answers(holder string, catalogue *problem.Catalogue) server.Handler {
	return func(_ context.Context, request *server.Request) (*server.Answer, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.failure != "" {
			return nil, catalogue.New(h.failure)
		}
		if request.Call.Token != nil {
			return nil, catalogue.New("forbidden.denied")
		}
		after := request.Query.Get("after")
		asked := []string{holder, request.Call.Caller, request.Call.Purpose, request.Path["request"], after}
		h.asked = append(h.asked, strings.TrimSpace(strings.Join(asked, " ")))
		page := maps.Clone(content[holder])
		if after == "" {
			page["next"] = h.second
		}
		return server.JSON(http.StatusOK, page), nil
	}
}

// fail lets every export fail with a reason; an empty one ends that.
func (h *shelves) fail(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failure = reason
}

// asks returns who has asked for what, as "<holder> <caller> <purpose> <request> <after>".
func (h *shelves) asks() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string{}, h.asked...)
}
