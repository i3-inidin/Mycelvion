// What other components answer through K01, as the browser of a person sees it.

package main

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// step and claim are events on the way to an answer.
	step  = `{"step":"retrieval"}`
	claim = `{"citations":[{"passage":"01938d1e-7a3b-7c4d-8e5f-0a1b2c3d4e5f","status":"reviewed"}],` +
		`"status":"reviewed","text":"Fungi are not plants."}`
	question = `{"question":"What are fungi?"}`
	streamed = `{"question":"What are fungi?","stream":true}`
)

// signedIn returns an entrance with somebody who is signed in, and the header that their changes need.
func signedIn(t *testing.T, settings map[string]string) (*entrance, []string) {
	t.Helper()
	entrance := enter(t, settings)
	entrance.signIn()
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	return entrance, []string{"Mycelvion-CSRF", own.Proof}
}

// questions is the address for the questions of a conversation.
func questions() string { return "/api/v1/conversations/" + string(wire.NewID()) + "/questions" }

func TestOtherComponentsAnswerAPerson(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	id, knowledge := string(wire.NewID()), entrance.behind["k09"]
	for _, each := range []struct {
		method, path, body string
		at                 *provider
		operation, purpose string
		status             int
		// query and sent are what the component gets.
		query, sent string
	}{
		{"GET", "/api/v1/conversations?limit=2&other=7", "", entrance.assistant,
			"listConversations", "answer-question", 200, "limit=2", ""},
		{"POST", "/api/v1/conversations", "", entrance.assistant,
			"startConversation", "answer-question", 201, "", `{"channel":"web"}`},
		{"POST", "/api/v1/conversations", `{"language":"de","channel":"slack"}`, entrance.assistant,
			"startConversation", "answer-question", 201, "", `{"channel":"web","language":"de"}`},
		{"GET", "/api/v1/conversations/" + id, "", entrance.assistant,
			"getConversation", "answer-question", 200, "", ""},
		{"DELETE", "/api/v1/conversations/" + id, "", entrance.assistant,
			"deleteConversation", "answer-question", 202, "", ""},
		{"POST", "/api/v1/answers/" + id + "/feedback", `{"class":"wrong"}`, entrance.assistant,
			"giveFeedback", "learn", 202, "", `{"class":"wrong"}`},
		{"POST", "/api/v1/search", `{"query":"fungi"}`, knowledge,
			"retrieve", "answer-question", 200, "", `{"query":"fungi"}`},
		{"GET", "/api/v1/passages/" + id, "", knowledge,
			"getPassage", "answer-question", 200, "", ""},
		{"GET", "/api/v1/me/budgets?mine=false", "", entrance.behind["k16"],
			"listBudgets", "personal-memory", 200, "mine=true", ""},
		{"GET", "/api/v1/incidents?limit=2&state=open&other=7", "", entrance.behind["k21"],
			"listIncidents", "operations", 200, "limit=2&state=open", ""},
	} {
		expected := each.at.answers(each.operation, each.status)
		response, text := entrance.send(each.method, each.path, each.body, proof...)
		if response.StatusCode != each.status || text != expected {
			t.Errorf("%s: status %d, %s", each.operation, response.StatusCode, text)
			continue
		}
		asked := each.at.last()
		if query := asked.Query.Encode(); asked.Operation.ID != each.operation || query != each.query ||
			string(asked.Body) != each.sent {
			t.Errorf("%s gets %q with %s", asked.Operation.ID, query, asked.Body)
		}
		if call := asked.Call; call.Purpose != each.purpose || call.Token.Subject != person ||
			string(call.Run) != response.Header.Get(callctx.HeaderRun) {
			t.Errorf("%s runs as %+v", each.operation, call)
		}
	}
}

func TestAQuestionGetsItsAnswer(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	whole := string(entrance.assistant.sample("ask", http.StatusOK).Body)
	entrance.assistant.tells("ask", nil, "status", step, "claim", claim, "done", whole)
	response, text := entrance.send(http.MethodPost, questions(), question, proof...)
	if response.StatusCode != http.StatusOK || text != whole {
		t.Errorf("in one piece: status %d, %s", response.StatusCode, text)
	}
	if sent := string(entrance.assistant.last().Body); sent != streamed {
		t.Errorf("K05 is asked %s", sent)
	}
	response, text = entrance.send(http.MethodPost, questions(), streamed, proof...)
	expected := "event: status\ndata: " + step + "\n\nevent: claim\ndata: " + claim +
		"\n\nevent: done\ndata: " + whole + "\n\n"
	if response.Header.Get("Content-Type") != "text/event-stream" || text != expected {
		t.Errorf("as a stream: status %d, %s", response.StatusCode, text)
	}
}

// failureIn reads what the person learns about a failure, from an error or from the last event of a stream.
func failureIn(t *testing.T, text string) map[string]any {
	t.Helper()
	if _, last, isStream := strings.Cut(text, "event: error\ndata: "); isStream {
		text = last
	}
	var members map[string]any
	if err := json.Unmarshal([]byte(text), &members); err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	return members
}

func TestAnAnswerWithoutItsEndIsNone(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	for name, each := range map[string]struct {
		end  error
		code string
	}{
		"the stream just ends": {nil, "k01.unavailable.provider"},
		"K05 fails":            {problem.Shared("k05").New("halted.keys"), "k01.halted.provider"},
		"K05 may not say it":   {problem.Shared("k05").New("forbidden.denied"), "k01.forbidden.denied"},
	} {
		entrance.assistant.tells("ask", each.end, "claim", claim)
		response, text := entrance.send(http.MethodPost, questions(), question, proof...)
		failure := failureIn(t, text)
		if response.StatusCode < http.StatusBadRequest || failure["code"] != each.code {
			t.Errorf("%s, in one piece: status %d, %s", name, response.StatusCode, text)
		}
		_, text = entrance.send(http.MethodPost, questions(), streamed, proof...)
		if last := failureIn(t, text); last["code"] != each.code || len(last) != len(failure) {
			t.Errorf("%s, as a stream: %s", name, text)
		}
		for _, inside := range []string{"origin", "hops", "evidence", "detail"} {
			if failure[inside] != nil {
				t.Errorf("%s: the person learns the %s", name, inside)
			}
		}
	}
}

func TestARefusalSaysWhatIsInTheWay(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	title := func(reason string) string { return problem.Shared("k05").New(reason).Title }
	for reason, expected := range map[string]struct {
		status       int
		code, detail string
		wait         time.Duration
	}{
		"invalid.request":        {http.StatusBadRequest, "k01.invalid.request", "said by K05", 0},
		"invalid.not_found":      {http.StatusNotFound, "k01.invalid.not_found", "said by K05", 0},
		"invalid.context":        {http.StatusInternalServerError, "k01.internal.unexpected", "", 0},
		"conflict.idempotency":   {http.StatusConflict, "k01.conflict.state", title("conflict.idempotency"), 0},
		"forbidden.denied":       {http.StatusForbidden, "k01.forbidden.denied", "", 0},
		"unavailable.overloaded": {http.StatusTooManyRequests, "k01.unavailable.overloaded", "", 7 * time.Second},
		"unavailable.not_built":  {http.StatusNotImplemented, "k01.unavailable.not_built", "", 0},
	} {
		entrance.assistant.refuses("giveFeedback", reason,
			problem.WithDetail("said by K05"), problem.WithRetryAfter(expected.wait))
		path := "/api/v1/answers/" + string(wire.NewID()) + "/feedback"
		response, text := entrance.send(http.MethodPost, path, `{"class":"wrong"}`, proof...)
		failure := failureIn(t, text)
		detail, _ := failure["detail"].(string)
		if response.StatusCode != expected.status || failure["code"] != expected.code || detail != expected.detail {
			t.Errorf("%s: status %d, %s", reason, response.StatusCode, text)
		}
		if waits := response.Header.Get("Retry-After"); (waits == "7") != (expected.wait > 0) {
			t.Errorf("%s: the browser waits %q seconds", reason, waits)
		}
	}
}

func TestWithoutTheAssistantThereIsNoAnswer(t *testing.T) {
	entrance, proof := signedIn(t, map[string]string{"K05_ADDRESS": "https://127.0.0.1:1"})
	for _, body := range []string{question, streamed} {
		response, text := entrance.send(http.MethodPost, questions(), body, proof...)
		if failure := failureIn(t, text); failure["code"] != "k01.unavailable.provider" {
			t.Errorf("status %d, %s", response.StatusCode, text)
		}
	}
}
