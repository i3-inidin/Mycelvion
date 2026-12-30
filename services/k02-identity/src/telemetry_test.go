// Test of what K02 tells K15 (K15 LLD 2). No other component knows who somebody is, so everything that
// its units report is searched for what they know about a person.

package main

import (
	"crypto/rand"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
)

func TestK15LearnsNothingAboutPeople(t *testing.T) {
	pusher, ctx, subject := openPusher(t), servicetest.Run(t), rand.Text()
	ada := pusher.bring(strings.Replace(adaText, "7f1c", subject, 1))
	pusher.idm.SignIn(idmtest.Person{
		Subject: subject, User: "ada", Display: "Ada Example", Groups: []string{"g-works"},
	}, 0)
	_, first := pusher.session(ctx)
	// What goes wrong says more than what goes well.
	if status := pusher.change(ada, `{"op": "replace", "path": "userName"}`); status != http.StatusBadRequest {
		t.Errorf("a change without a value: %d", status)
	}
	if status := pusher.change(ada, `{"op": "replace", "path": "active", "value": false}`); status != http.StatusOK {
		t.Errorf("suspended: %d", status)
	}
	if _, failure := pusher.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of a suspended person: %q", failure)
	}
	if answer := pusher.signIn(pusher.browser(home), nil); answer.Get("error") != "access_denied" {
		t.Errorf("K01 reads %v", answer)
	}
	for workload, running := range map[string]*trusttest.Unit{"k02": pusher.unit, "k02-directory": pusher.second} {
		if err := running.Stop(); err != nil {
			t.Errorf("%s ends with %v", workload, err)
		}
		said := pusher.Collector.Reported(workload)
		if !strings.Contains(said, "request answered") {
			t.Errorf("%s reports %d characters without its requests", workload, len(said))
		}
		for name, value := range map[string]string{
			"pseudonym": string(ada), "subject": subject, "name": "Ada Example", "address": "ada@example.org",
			"session": pusher.claim(first.Identity, "sid"), "access token": first.Access,
			"id_token": first.Identity, "token of the IDM": pusher.token,
		} {
			if strings.Contains(said, value) {
				t.Errorf("%s tells K15 the %s of a person", workload, name)
			}
		}
	}
}
