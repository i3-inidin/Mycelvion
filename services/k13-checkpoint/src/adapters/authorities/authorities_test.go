package authorities

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// text is what gets a time stamp.
var text = []byte("mycelvion/example\n8\n")

// serve lets an authority answer at an address.
func serve(t *testing.T, authority http.Handler) *url.URL {
	t.Helper()
	server := httptest.NewServer(authority)
	t.Cleanup(server.Close)
	return addressOf(t, server.URL+"/tsa")
}

// addressOf reads an address.
func addressOf(t *testing.T, text string) *url.URL {
	t.Helper()
	address, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

// gone returns an address where nobody answers any more.
func gone(t *testing.T) *url.URL {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	return addressOf(t, server.URL)
}

// trust returns the authorities of a reader who trusts one.
func trust(t *testing.T, authority *timestamptest.Authority) *timestamp.Authorities {
	t.Helper()
	trusted, err := timestamp.ParseAuthorities(authority.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	return trusted
}

// comes checks that a time stamp comes from one of the addresses.
func comes(t *testing.T, trusted *timestamp.Authorities, addresses ...*url.URL) {
	t.Helper()
	stamp, err := New(addresses, trusted).Stamp(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := timestamp.Open(stamp.Token, text, trusted)
	if err != nil || !opened.Time.Equal(stamp.Time.Time) || stamp.Provider != "127.0.0.1" {
		t.Errorf("%+v, %v; the token says %s", stamp, err, opened.Time)
	}
}

func TestATimeStampComes(t *testing.T) {
	authority := timestamptest.New(t)
	comes(t, trust(t, authority), serve(t, authority))
}

func TestTheSecondAuthorityIsAskedWhenTheFirstHasNone(t *testing.T) {
	authority, stranger := timestamptest.New(t), timestamptest.New(t)
	comes(t, trust(t, authority), gone(t), serve(t, authority))
	comes(t, trust(t, authority), serve(t, stranger), serve(t, authority))
	if stranger.Asked() != 1 || authority.Asked() != 2 {
		t.Errorf("asked %d and %d times", stranger.Asked(), authority.Asked())
	}
	comes(t, trust(t, authority), serve(t, authority), serve(t, stranger))
	if stranger.Asked() != 1 {
		t.Error("the second authority was asked although the first has answered")
	}
}

// fails checks why no time stamp comes. Only an authority that has answered has an outage.
func fails(t *testing.T, trusted *timestamp.Authorities, outage bool, reason string, addresses ...*url.URL) {
	t.Helper()
	stamp, err := New(addresses, trusted).Stamp(t.Context(), text)
	if err == nil || errors.Is(err, stamps.ErrOutage) != outage || !strings.Contains(err.Error(), reason) {
		t.Errorf("%+v, %v; expected %q", stamp, err, reason)
	}
}

func TestAnAnswerWithoutATimeStampIsAnOutage(t *testing.T) {
	authority, refusing := timestamptest.New(t), timestamptest.New(t)
	refusing.Change(timestamptest.Changes{Refusal: 2})
	working := serve(t, authority)
	for reason, handler := range map[string]http.Handler{
		"status 503": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}),
		"status 307":       http.RedirectHandler(working.String(), http.StatusTemporaryRedirect),
		"gave no time":     refusing,
		"no valid time":    http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(text) }),
		"unknown authorit": timestamptest.New(t),
		"more than 65536 bytes": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(make([]byte, timestamp.MaxAnswer+1))
		}),
	} {
		t.Run(reason, func(t *testing.T) {
			fails(t, trust(t, authority), true, reason, serve(t, handler))
		})
	}
	if authority.Asked() != 0 {
		t.Error("an authority was asked that nobody has chosen")
	}
}

func TestNobodyAnswers(t *testing.T) {
	authority := timestamptest.New(t)
	fails(t, nil, false, "no authority for time stamps is set")
	fails(t, trust(t, authority), false, "127.0.0.1: ", gone(t))
	busy := serve(t, http.NotFoundHandler())
	fails(t, trust(t, authority), true, "status 404", gone(t), busy)
	cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("half"))
	})
	fails(t, trust(t, authority), false, "unexpected EOF", serve(t, cut))
}
