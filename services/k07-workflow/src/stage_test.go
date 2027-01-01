// The stage of the tests: the running unit with a real engine. K02, K03, K04, K13 and K14 are stand-ins.

package main

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/engine/enginetest"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/api"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
)

// The people of the tests. The author and the colleague work in the area works, the outsider in trade.
const (
	author    wire.Pseudonym = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	colleague wire.Pseudonym = "p-bbbbbbbbbbbbbbbbbbbbbbbbbb"
	outsider  wire.Pseudonym = "p-ffffffffffffffffffffffffff"
)

// areas says in which area somebody works.
var areas = map[wire.Pseudonym]wire.Area{author: "works", colleague: "works", outsider: "trade"}

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	unit      *trusttest.Unit
	directory *directory
	clients   map[wire.Pseudonym]*client.Client
}

// begin runs the unit without an event transport. K03 lets only the owner of a workflow start it, as the rules
// of a new installation do.
func begin(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, clients: map[wire.Pseudonym]*client.Client{}}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		about := asked.Resource.Attributes
		return asked.Action == "workflow.start" && asked.DataClass == "internal" &&
			asked.Resource.Type == "Target" && about["kind"] == "workflow" &&
			about["area"] == string(areas[asked.Subject]) && about["owner"] == string(asked.Subject)
	})
	settings := enginetest.Start(t, made.Installation).Settings
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	made.directory, settings["K04_ADDRESS"] = newDirectory(t, made.Kernel)
	made.unit = made.Start(component(), settings)
	return made
}

// call sends a request of a person through K01 and returns the code of an error, without the component, and its
// detail.
func (s *stage) call(by wire.Pseudonym, operation string, input client.Input, into any) (code, detail string) {
	s.t.Helper()
	call := callctx.NewCall("act-on-behalf")
	call.Token = &callctx.Token{Subject: by, Area: areas[by]}
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	if s.clients[by] == nil {
		s.clients[by] = s.Client("k01", client.Provider{
			Workload: "k07", Address: s.unit.Address(), Contract: api.Workflow,
		}, s.Issuer.Session(callctx.Token{Subject: by, Area: areas[by]}))
	}
	_, err := s.clients[by].Call(ctx, operation, input, into)
	if err == nil {
		return "", ""
	}
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k07."), received.Detail
	}
	return err.Error(), ""
}

// order is a definition that somebody registers. Without a key it gets one of its own.
type order struct {
	by   wire.Pseudonym
	text string
	key  string
	// late leaves out the risk class, as for a later version.
	late bool
}

// register registers a definition.
func (s *stage) register(wanted order) (made library.Info, code, detail string) {
	s.t.Helper()
	key, query := wanted.key, url.Values{"risk_class": {"limited"}}
	if key == "" {
		key = string(wire.NewID())
	}
	if wanted.late {
		query = nil
	}
	code, detail = s.call(wanted.by, "registerDefinition", client.Input{
		Query: query, Header: http.Header{"Idempotency-Key": {key}},
		Raw: []byte(wanted.text), MediaType: "application/yaml",
	}, &made)
	return made, code, detail
}

// admitted registers the workflow invoice-intake for the author and lets somebody admit it.
func (s *stage) admitted() {
	s.t.Helper()
	if _, code, detail := s.register(order{by: author, text: text(s.t, "invoice-intake")}); code != "" {
		s.t.Fatalf("%s: %s", code, detail)
	}
	s.directory.admit(s.t, "invoice-intake", "1.2.0")
}

// offered returns the names and versions that somebody may start, in their order.
func (s *stage) offered(by wire.Pseudonym) string {
	s.t.Helper()
	var found []library.Info
	if code, detail := s.call(by, "listDefinitions", client.Input{}, &found); code != "" {
		s.t.Fatalf("list the definitions: %s, %s", code, detail)
	}
	names := make([]string, len(found))
	for index, each := range found {
		names[index] = each.Name + " " + each.Version
	}
	return strings.Join(names, ", ")
}

// text returns a definition of the examples, with some texts replaced: the old one, the new one, and so on.
func text(t *testing.T, name string, changes ...string) string {
	t.Helper()
	place := "domain/definition/testdata/" + name + ".yaml"
	found, err := os.ReadFile(place) //nolint:gosec // only the tests name files
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(changes...).Replace(string(found))
}
