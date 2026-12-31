// How a session ends, as the browser and the other components see it.

package main

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// signOut lets the application end the session and returns the value that has opened it.
func (e *entrance) signOut() string {
	e.t.Helper()
	value := e.cookie(sessionCookie)
	_, own := e.ask(http.MethodGet, "/web/v1/session", "")
	response, text := e.send(http.MethodDelete, "/web/v1/session", "", "Mycelvion-CSRF", own.Proof)
	if response.StatusCode != http.StatusNoContent || e.cookie(sessionCookie) != "" {
		e.t.Fatalf("status %d, %s; the browser still has %q", response.StatusCode, text, e.cookie(sessionCookie))
	}
	return value
}

// awaited reports whether something is the case within a minute.
func awaited(is func() bool) bool {
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if is() {
			return true
		}
	}
	return false
}

// changes returns the entries about sessions, once there are as many of them as expected.
func (e *entrance) changes(expected int) []trusttest.Entry {
	e.t.Helper()
	var found []trusttest.Entry
	if !awaited(func() bool { found = e.kernel.Chain.Entries("k01.session"); return len(found) >= expected }) {
		e.t.Fatalf("%d entries about sessions, expected %d", len(found), expected)
	}
	return found
}

func TestAPersonSignsOut(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	value := entrance.signOut()
	status, over := entrance.ask(http.MethodGet, "/web/v1/session", "", "Cookie", sessionCookie+"="+value)
	if status != http.StatusUnauthorized || over.Code != "k01.forbidden.signed_out" {
		t.Errorf("the value still opens the session: status %d, %+v", status, over)
	}
	written := entrance.changes(2)
	if last := written[1]; string(last.Fields) != `{"channel":"web","change":"ended","client":"s-k01"}` ||
		last.Run != written[0].Run || last.Purpose != "system.sessions" || last.Principal != "" {
		t.Errorf("the entry about the end is %+v", last)
	}
	if !awaited(func() bool { return entrance.kernel.Issuer.Sessions(person) == 0 }) {
		t.Error("K02 does not know that the session has ended")
	}
}

func TestNobodyWaitsForOthersToSignOut(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.kernel.Chain.Fail("halted.provider")
	entrance.signOut()
	if !awaited(func() bool { return entrance.kernel.Issuer.Sessions(person) == 0 }) {
		t.Error("K02 does not learn about the end as long as K13 does not answer")
	}
	entrance.kernel.Chain.Fail("")
	if written := entrance.changes(2); len(written) != 2 {
		t.Errorf("%d entries about sessions, expected 2", len(written))
	}
}

func TestAPersonSignsOutDuringAHalt(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.halt()
	entrance.signOut()
}

// rest lets all sessions wait for some time without anybody using them.
func (h *hearing) rest(length time.Duration) {
	h.t.Helper()
	err := h.database.Write(h.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(h.t.Context(), "UPDATE session SET used = used - make_interval(secs => $1)", length.Seconds())
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

// A page that has told a person of the end signs out. K02 may have given a token meanwhile, so it has to hear
// of the end although nobody has signed out in time.
func TestK02HearsOfAnEndByTime(t *testing.T) {
	hearing := hear(t)
	hearing.signIn()
	_, own := hearing.ask(http.MethodGet, "/web/v1/session", "")
	hearing.rest(time.Hour)
	status, over := hearing.ask(http.MethodDelete, "/web/v1/session", "", "Mycelvion-CSRF", own.Proof)
	if status != http.StatusUnauthorized || over.Code != "k01.forbidden.signed_out" {
		t.Errorf("status %d, %+v", status, over)
	}
	if last := hearing.changes(2)[1]; string(last.Fields) != `{"channel":"web","change":"expired","client":"s-k01"}` {
		t.Errorf("the entry about the end is %+v", last)
	}
	if !awaited(func() bool { return hearing.kernel.Issuer.Sessions(person) == 0 }) {
		t.Error("K02 keeps the session")
	}
}

// Another tab may have gone on with the session that a page has found over.
func TestAPageEndsASessionOnlyIfItsTimeIsOver(t *testing.T) {
	const onlyIfOver = "/web/v1/session?only_if_over="
	hearing := hear(t)
	hearing.signIn()
	value := hearing.cookie(sessionCookie)
	_, own := hearing.ask(http.MethodGet, "/web/v1/session", "")
	if status, _ := hearing.ask(http.MethodDelete, onlyIfOver+"true", ""); status != http.StatusForbidden {
		t.Errorf("without the proof: status %d", status)
	}
	for _, each := range []struct {
		given, code string
		status      int
	}{
		{"true", "k01.conflict.goes_on", http.StatusConflict},
		{"TRUE", "k01.conflict.goes_on", http.StatusConflict},
		{"perhaps", "k01.invalid.request", http.StatusBadRequest},
	} {
		status, refused := hearing.ask(http.MethodDelete, onlyIfOver+each.given, "", "Mycelvion-CSRF", own.Proof)
		if status != each.status || refused.Code != each.code || hearing.cookie(sessionCookie) != value {
			t.Errorf("%s: status %d, %+v, the browser has %q", each.given, status, refused,
				hearing.cookie(sessionCookie))
		}
	}
	if status, found := hearing.ask(http.MethodGet, "/web/v1/session", ""); status != http.StatusOK {
		t.Errorf("the session does not go on: status %d, %+v", status, found)
	}
	hearing.rest(time.Hour)
	status, over := hearing.ask(http.MethodDelete, onlyIfOver+"true", "", "Mycelvion-CSRF", own.Proof)
	if status != http.StatusUnauthorized || over.Code != "k01.forbidden.signed_out" {
		t.Errorf("status %d, %+v", status, over)
	}
	if last := hearing.changes(2)[1]; string(last.Fields) != `{"channel":"web","change":"expired","client":"s-k01"}` {
		t.Errorf("the entry about the end is %+v", last)
	}
	hearing.signIn()
	_, own = hearing.ask(http.MethodGet, "/web/v1/session", "")
	response, text := hearing.send(http.MethodDelete, onlyIfOver+"false", "", "Mycelvion-CSRF", own.Proof)
	if response.StatusCode != http.StatusNoContent || hearing.cookie(sessionCookie) != "" {
		t.Errorf("the person cannot sign out: status %d, %s", response.StatusCode, text)
	}
}

func TestABrowserHasOneSessionAtATime(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	entrance.ask(http.MethodPut, "/web/v1/session/area", `{"area":"works"}`, "Mycelvion-CSRF", own.Proof)
	entrance.signIn("default", "works")
	if status, found := entrance.ask(http.MethodGet, "/web/v1/session", ""); found.Area != "works" {
		t.Errorf("the person goes on elsewhere: status %d, %+v", status, found)
	}
	written := entrance.changes(3)
	ended := slices.IndexFunc(written, func(entry trusttest.Entry) bool {
		return string(entry.Fields) == `{"channel":"web","change":"ended","client":"s-k01"}`
	})
	if ended < 0 || written[ended].Run != written[0].Run {
		t.Errorf("the entries about the sessions are %+v", written)
	}
	if !awaited(func() bool { return entrance.kernel.Issuer.Sessions(person) == 1 }) {
		t.Errorf("the person has %d sessions at K02", entrance.kernel.Issuer.Sessions(person))
	}
}
