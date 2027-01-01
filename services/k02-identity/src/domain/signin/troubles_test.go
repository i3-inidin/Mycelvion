// Tests of what an administrator learns about a connection (K02 LLD part 4, 3).

package signin_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// One sign-in is enough: at a small organisation nobody else may try for hours.
func TestAFaultOfTheConnectionIsKnownForAnHour(t *testing.T) {
	refused := func(reason signin.Reason) error { return signin.Refuse(reason, errors.New("a name in the answer")) }
	for wanted, failure := range map[string]error{
		"id_token":            refused(signin.BadToken),
		"auth_time":           refused(signin.BadTime),
		"subject":             refused(signin.NoSubject),
		"groups":              refused(signin.BadGroups),
		"unusable":            refused(signin.Unusable),
		"does not accept K02": signin.ErrNotAccepted,
	} {
		synctest.Test(t, func(t *testing.T) {
			bench := newBench(t)
			state := bench.begin(request())
			bench.noAnswer = failure
			step, err := bench.finish(state)
			if err != nil {
				t.Fatal(err)
			}
			if answer := bench.answer(step); answer.Get("error") != "server_error" {
				t.Errorf("%s: the client gets %v", wanted, answer)
			}
			said := bench.Trouble("staff")
			if said == nil {
				t.Fatalf("%s: the administrator reads nothing", wanted)
			}
			text := said.Error()
			if !strings.Contains(text, wanted) || !strings.Contains(text, string(step.Run)) {
				t.Errorf("%s: the administrator reads %q", wanted, text)
			}
			if strings.Contains(text, "a name") {
				t.Errorf("%s: the health report has more than it needs: %q", wanted, text)
			}
			if other := bench.Trouble("partners"); other != nil {
				t.Errorf("%s: another connection has %v", wanted, other)
			}
			time.Sleep(time.Hour)
			if said := bench.Trouble("staff"); said != nil {
				t.Errorf("%s: an hour later %v", wanted, said)
			}
		})
	}
}

// Nobody may call an administrator by an address that they have changed, or because they are not allowed in.
func TestWhatABrowserCanBringAboutIsNoFault(t *testing.T) {
	for _, failure := range []error{
		signin.Refuse(signin.OtherIDM, nil), signin.Refuse(signin.ByIDM, nil), signin.Refuse(signin.SignInTime, nil),
		signin.Refuse(signin.NotAllowed, nil), signin.ErrNoIDM, halted(),
	} {
		bench := newBench(t)
		state := bench.begin(request())
		bench.noAnswer = failure
		if step, err := bench.finish(state); err != nil || step.Failure == nil {
			t.Fatalf("%v: %+v, %v", failure, step, err)
		}
		if said := bench.Trouble("staff"); said != nil {
			t.Errorf("%v: the administrator reads %v", failure, said)
		}
	}
}
