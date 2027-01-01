// Tests of the simulator, asked in place of K06 (K08 LLD 4.2).

package main

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// calls sends the call of a tool as K06 does and returns the code of an error, without the component.
func (s *stage) calls(test wire.ID, tool, operation string, arguments members, into any) string {
	s.t.Helper()
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("system.agent-test"))
	defer end()
	_, err := s.Client("k06", s.provider(), nil).Call(ctx, "callSimulatedTool", client.Input{Body: members{
		"test": test, "tool": tool, "operation": operation, "arguments": arguments,
	}}, into)
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k08.")
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestTheSimulatorAnswersWithTheCase(t *testing.T) {
	t.Parallel()
	stage := start(t)
	_, begun, release := stage.held()
	ids, _ := stage.runtime.Sessions("searches")
	var answer runs.Returned
	if code := stage.calls(ids[0], "crm", "search", members{"id": 17}, &answer); code != "" {
		t.Fatalf("a call that the case knows: %q", code)
	}
	var response struct {
		Late bool `json:"late"`
	}
	if err := json.Unmarshal(answer.Response, &response); err != nil {
		t.Fatal(err)
	}
	if !response.Late || answer.Call == "" || answer.DataClass != "internal" || answer.Trust != "external" {
		t.Errorf("answer %+v", answer)
	}
	for name, each := range map[string]struct {
		test            wire.ID
		tool, operation string
		arguments       members
		want            string
	}{
		"other arguments":          {ids[1], "crm", "search", members{"id": 99}, "invalid.no_response"},
		"without the member":       {ids[1], "crm", "search", members{}, "invalid.no_response"},
		"another tool":             {ids[1], "mail", "search", members{"id": 17}, "invalid.no_response"},
		"another operation":        {ids[1], "crm", "find", members{"id": 17}, "invalid.no_response"},
		"a test that is not there": {wire.NewID(), "crm", "search", members{"id": 17}, "invalid.not_found"},
	} {
		if code := stage.calls(each.test, each.tool, each.operation, each.arguments, nil); code != each.want {
			t.Errorf("%s: %q", name, code)
		}
	}
	release()
	// The transcript of the first test does not have the call of this test.
	if run := stage.ends(begun.ID); run.State != runs.Review {
		t.Errorf("run %+v", run)
	}
	if code := stage.calls(ids[2], "crm", "search", members{"id": 17}, nil); code != "conflict.state" {
		t.Errorf("a test that has ended: %q", code)
	}
}
