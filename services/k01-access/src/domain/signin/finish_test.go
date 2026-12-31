package signin_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

func TestTheAnswerOfK02DecidesHowASignInEnds(t *testing.T) {
	halted := signin.Return{Error: "temporarily_unavailable", Class: "halted"}
	unclear := signin.Return{Error: "temporarily_unavailable", Class: "internal"}
	for name, each := range map[string]struct {
		came    signin.Return
		fresh   bool
		failure error
		address string
	}{
		"a good code":     {signin.Return{Code: "the code"}, false, nil, "/spaces"},
		"another code":    {signin.Return{Code: "a code"}, false, signin.ErrStale, ""},
		"nothing":         {signin.Return{}, false, signin.ErrStale, ""},
		"another issuer":  {signin.Return{Code: "the code", Issuer: "https://k03"}, false, signin.ErrStale, ""},
		"a refusal":       {signin.Return{Error: "access_denied"}, false, signin.ErrRefused, ""},
		"too old":         {signin.Return{Error: "login_required"}, false, nil, "https://k02"},
		"too old again":   {signin.Return{Error: "login_required"}, true, signin.ErrRefused, ""},
		"K02 is away":     {signin.Return{Error: "temporarily_unavailable"}, false, signin.ErrAway, ""},
		"K02 is halted":   {halted, false, signin.ErrHalted, ""},
		"another class":   {unclear, false, signin.ErrAway, ""},
		"no halt at all":  {signin.Return{Error: "access_denied", Class: "halted"}, false, signin.ErrRefused, ""},
		"a broken IDM":    {signin.Return{Error: "server_error"}, false, signin.ErrUnusable, ""},
		"an unknown word": {signin.Return{Error: "some_error"}, false, signin.ErrStale, ""},
	} {
		k02, kept, begun := &provider{}, attempts{}, &sessions{}
		run := wire.NewID()
		kept[[2]string{"state", "browser"}] = signin.Attempt{
			Wish: signin.Wish{Page: "/spaces", Fresh: each.fresh}, Proof: signin.Proof{Nonce: "once"}, Run: run,
		}
		each.came.State = "state"
		if each.came.Issuer == "" {
			each.came.Issuer = "https://k02"
		}
		next, err := newService(k02, kept, begun).Finish(servicetest.Run(t), each.came, "browser")
		if !errors.Is(err, each.failure) || next.Address != each.address || next.Run != run {
			t.Errorf("%s: the browser goes to %+v, %v", name, next, err)
		}
		expected := 0
		if each.address == "/spaces" {
			expected = 1
		}
		if len(begun.begun) != expected || (next.Session != "") != (expected == 1) {
			t.Errorf("%s: %d sessions begin, the browser gets %q", name, len(begun.begun), next.Session)
		}
	}
}

func TestASessionBeginsInTheNameOfThePerson(t *testing.T) {
	k02, kept, begun := &provider{}, attempts{}, &sessions{}
	run := wire.NewID()
	kept[[2]string{"state", "browser"}] = signin.Attempt{
		Wish: signin.Wish{Connection: "partners"}, Proof: signin.Proof{Nonce: "once"}, Run: run,
	}
	came := signin.Return{State: "state", Issuer: "https://k02", Code: "the code"}
	service := newService(k02, kept, begun)
	first, err := service.Finish(servicetest.Run(t), came, "browser")
	if err != nil {
		t.Fatal(err)
	}
	if first.Connection != "partners" || begun.begun[0].Connection != "partners" {
		t.Errorf("the connection is %q, that of the session %q", first.Connection, begun.begun[0].Connection)
	}
	if begun.begun[0].Run != run || begun.names[0] != person || k02.call.Run != run {
		t.Errorf("the session is %+v, its entry is in the name of %q", begun.begun[0], begun.names[0])
	}
	next, err := service.Finish(servicetest.Run(t), came, "browser")
	if !errors.Is(err, signin.ErrStale) || next.Run != "" {
		t.Errorf("a second return leads to %+v, %v", next, err)
	}
}

func TestANewSessionReplacesTheOneBefore(t *testing.T) {
	for before, expected := range map[wire.Area]wire.Area{"works": "works", "elsewhere": "default"} {
		k02, former := &provider{}, &session.Session{ID: wire.NewID(), Area: before}
		begun := &sessions{open: former}
		service := newService(k02, attempts{}, begun)
		if _, err := service.Begin(servicetest.Run(t), signin.Wish{Page: "/"}, "browser", "a value"); err != nil {
			t.Fatal(err)
		}
		came := signin.Return{State: k02.state, Issuer: "https://k02", Code: "the code"}
		if _, err := service.Finish(servicetest.Run(t), came, "browser"); err != nil {
			t.Fatal(err)
		}
		if begun.ended != former.ID || begun.begun[0].Area != expected {
			t.Errorf("after one in %s, a session begins in %s; %q has ended", before, begun.begun[0].Area, begun.ended)
		}
	}
}

func TestASecondSignInIsAFreshOne(t *testing.T) {
	k02, kept, former := &provider{}, attempts{}, &signin.Former{Session: wire.NewID(), Area: "works"}
	kept[[2]string{"state", "browser"}] = signin.Attempt{
		Wish: signin.Wish{Page: "/spaces", Connection: "staff"}, Former: former,
	}
	came := signin.Return{State: "state", Issuer: "https://k02", Error: "login_required"}
	if _, err := newService(k02, kept, &sessions{}).Finish(servicetest.Run(t), came, "browser"); err != nil {
		t.Fatal(err)
	}
	again := kept[[2]string{k02.state, "browser"}]
	if again.Wish != (signin.Wish{Page: "/spaces", Connection: "staff", Fresh: true}) || again.Former != former {
		t.Errorf("K01 begins again with %+v", again)
	}
}
