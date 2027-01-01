// People of the tests who work over K01, as K01 calls K02 for them: with its own certificate, and with their
// token.

package main

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// visitor is a person who works over K01.
type visitor struct {
	id    wire.Pseudonym
	stage *stage
	call  callctx.Call
	calls *client.Client
}

// somebody lets the directory learn of a person of the area works, who then works over K01. K02 has what it
// needs from K03 by then.
func (s *stage) somebody(name string) *visitor {
	s.t.Helper()
	s.wait("the catalogues of K03", func() bool {
		return !strings.Contains(fmt.Sprint(s.unit.Report().Notices), "catalogues")
	})
	person := s.observe(directory.Observation{
		Subject: directory.Subject{Issuer: issuer, ID: name}, Source: directory.SCIM, Active: true,
		Names: directory.Names{Display: name + " Example", User: name}, Groups: []string{"g-works"},
	}).Pseudonym
	calls := s.Client("k01", tokens.Provider(s.unit.Address()), s.source("k01"))
	return &visitor{id: person, stage: s, call: s.called(person, "k01"), calls: calls}
}

// do calls an operation of K02 for the person and returns the code of the refusal.
func (v *visitor) do(operation string, input client.Input, answer any) string {
	v.stage.t.Helper()
	ctx, cancel := callctx.With(v.stage.t.Context(), v.call)
	defer cancel()
	_, err := v.calls.Call(ctx, operation, input, answer)
	if received, refused := client.Received(err); refused {
		v.stage.t.Logf("%s: %s: %s", operation, received.Code, received.Detail)
		return received.Code
	}
	if err != nil {
		v.stage.t.Fatal(err)
	}
	return ""
}

// request returns the parts of a request that changes something, as if somebody makes it for the first
// time.
func request(agent agents.Definition, body any) client.Input {
	return client.Input{
		Path: map[string]string{"agent": string(agent.ID)}, Body: body, Header: http.Header{
			"Idempotency-Key": {string(wire.NewID())},
			"If-Match":        {`"` + strconv.FormatInt(agent.Revision, 10) + `"`},
		},
	}
}

// patch returns the parts of a request that changes an agent. The contract takes only a merge patch, and the
// client sends what it encodes itself as plain JSON.
func (v *visitor) patch(agent agents.Definition, wanted map[string]any) client.Input {
	v.stage.t.Helper()
	text, err := json.Marshal(wanted)
	if err != nil {
		v.stage.t.Fatal(err)
	}
	input := request(agent, nil)
	input.Raw, input.MediaType = text, "application/merge-patch+json"
	return input
}
