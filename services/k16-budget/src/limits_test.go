// Tests of limits as K11 uses them (K16 LLD 3.2 and 5).

package main

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// judged is what K11 gets for an action.
type judged struct {
	Result      string           `json:"result"`
	Reservation seen             `json:"reservation"`
	Limits      []string         `json:"limits"`
	Undefined   []string         `json:"undefined"`
	Evidence    wire.EvidenceRef `json:"evidence"`
}

// limit adds a limit of the area default for a number of things per day.
func (s *stage) limit(name string, maximum int64, keys ...string) {
	s.t.Helper()
	s.execute(`INSERT INTO action_limit (id, area, name, unit, maximum, period, key)
VALUES ($1, 'default', $2, 'count', $3, 'day', coalesce($4::text[], '{}'))`, string(wire.NewID()), name, maximum, keys)
}

// mails asks for a mail with the given quantities.
func mails(quantities map[string]int64, recipients any) client.Input {
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body:   map[string]any{"quantities": quantities, "keys": map[string]any{"recipient": recipients}},
	}
}

// K11 gets a reservation and the place of its proof, commits what was done, and is denied when the
// limit is reached. Which limits deny is in the evidence chain.
func TestAnActionWithinItsLimits(t *testing.T) {
	s := start(t)
	s.limit("mail.recipient-day", 2, "principal", "recipient")
	calls := s.client("k11", of(anna))
	once := map[string]int64{"mail.recipient-day": 1}
	var allowed, denied judged
	request := mails(once, []string{"dana@example.org", "eli@example.org"})
	for range 2 {
		code := s.call(calls, "checkLimits", request, &allowed)
		if code != "" || allowed.Result != "allow" || allowed.Reservation.State != "open" ||
			allowed.Evidence.Hash == "" {
			t.Fatalf("the first mail: %+v, %q", allowed, code)
		}
	}
	sent := about(allowed.Reservation.ID, map[string]any{"quantities": map[string]int64{"mail.recipient-day": 2}})
	if code := s.call(calls, "commit", sent, nil); code != "" {
		t.Errorf("commit: %q", code)
	}
	both := map[string]int64{"mail.recipient-day": 1, "mail.week": 1}
	code := s.call(calls, "checkLimits", mails(both, "ELI@example.org"), &denied)
	if code != "" || denied.Result != "deny" || denied.Reservation.ID != "" ||
		!slices.Equal(denied.Limits, []string{"mail.recipient-day", "mail.week"}) ||
		!slices.Equal(denied.Undefined, []string{"mail.week"}) {
		t.Errorf("the second mail: %+v, %q", denied, code)
	}
	s.proves("k16.limit",
		fmt.Sprintf(`{"limits":["mail.recipient-day"],"reservation":%q,"result":"allow"}`, allowed.Reservation.ID),
		`{"limits":["mail.recipient-day","mail.week"],"result":"deny","undefined":["mail.week"]}`)
}

// proves compares the fields of the entries of a type, all of them about Anna.
func (s *stage) proves(kind string, wanted ...string) {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries(kind) {
		if entry.Principal != anna {
			s.t.Errorf("an entry about %q: %s", entry.Principal, entry.Fields)
		}
		found = append(found, string(entry.Fields))
	}
	if !slices.Equal(found, wanted) {
		s.t.Errorf("entries of type %s: %q instead of %q", kind, found, wanted)
	}
}

// A check that cannot be proven halts, and one that does not say to whom is a fault of the caller.
func TestChecksThatDoNotTakePlace(t *testing.T) {
	s := start(t)
	s.limit("mail.recipient-day", 1, "recipient")
	calls := s.client("k11", of(anna))
	once := map[string]int64{"mail.recipient-day": 1}
	s.Chain.Fail("halted.provider")
	if code := s.call(calls, "checkLimits", mails(once, "dana@example.org"), nil); code != "halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	s.Chain.Fail("")
	if held := s.count("SELECT coalesce(sum(reserved), 0)::bigint FROM counter"); held != 0 {
		t.Errorf("%d are reserved without proof", held)
	}
	if code := s.call(calls, "checkLimits", mails(once, "dana@example.org"), nil); code != "" {
		t.Errorf("with K13: %q", code)
	}
	nobody := mails(once, nil)
	nobody.Body = map[string]any{"quantities": once}
	if code := s.call(calls, "checkLimits", nobody, nil); code != "invalid.request" {
		t.Errorf("a mail to nobody: %q", code)
	}
}
