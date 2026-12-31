// What happens to somebody who asks for too much, as their browser sees it.

package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// refused sends a request until there have been too many of it. A minute can end in between, so twice as
// many as the limit may pass.
func (e *entrance) refused(limit int, method, path, body string, header ...string) {
	e.t.Helper()
	for range 2*limit + 1 {
		response, text := e.send(method, path, body, header...)
		if response.StatusCode != http.StatusTooManyRequests {
			continue
		}
		wait, err := strconv.Atoi(response.Header.Get("Retry-After"))
		if err != nil || wait < 1 || wait > 60 || !strings.Contains(text, `"k01.unavailable.too_many"`) {
			e.t.Errorf("%s has to wait for %d s, %v: %s", path, wait, err, text)
		}
		return
	}
	e.t.Errorf("%d calls of %s have passed", 2*limit+1, path)
}

func TestAPersonCanOnlyAskForSoMuch(t *testing.T) {
	entrance := enter(t, map[string]string{"QUESTIONS_PER_MINUTE": "1", "CALLS_PER_MINUTE": "5"})
	entrance.signIn()
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	entrance.refused(1, http.MethodPost, "/api/v1/conversations/"+string(wire.NewID())+"/questions",
		`{"question":"What is new?"}`, "Mycelvion-CSRF", own.Proof)
	entrance.refused(5, http.MethodGet, ownPath, "")
	entrance.refused(5, http.MethodPost, "/web/v1/session/continue", "", "Mycelvion-CSRF", own.Proof)
	if status, found := entrance.ask(http.MethodGet, "/web/v1/session", ""); status != http.StatusOK {
		t.Errorf("the application learns nothing about its session any more: status %d, %+v", status, found)
	}
}
