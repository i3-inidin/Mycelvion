// Tests with the store itself: it must understand the questions, and its answers must be right.

package measurements_test

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/measurements"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/measurements/storetest"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

const (
	agent  = "a-01hv5w7q3k8y2m4n6r9t0b1c2d"
	other  = "a-01hv5w7q3k8y2m4n6r9t0b1c2e"
	denied = "k11.forbidden.denied"
	broken = "k11.internal.unexpected"
)

func TestOnlyWhatIsNewIsCounted(t *testing.T) {
	store, now := storetest.Start(t), time.Now()
	yesterday := now.Add(-24 * time.Hour)
	store.Report(yesterday.Add(-70*time.Minute), "k11",
		storetest.Ready(), storetest.Refusals(agent, "", "", denied, 10), storetest.Requests(denied, 10))
	store.Report(yesterday.Add(-10*time.Minute), "k11",
		storetest.Ready(), storetest.Refusals(agent, "", "", denied, 14), storetest.Requests(denied, 14))
	// The unit has been silent for the last minutes of the hour before; an agent and an error are new.
	store.Report(now.Add(-70*time.Minute), "k11", storetest.Ready(),
		storetest.Refusals(agent, "", "", denied, 20), storetest.Requests(denied, 20), storetest.Requests("ok", 500))
	store.Report(now.Add(-20*time.Minute), "k11", storetest.Ready(),
		storetest.Refusals(agent, "", "", denied, 23), storetest.Refusals(other, "mail", "mail.send", denied, 2),
		storetest.Requests(denied, 23), storetest.Requests(broken, 6), storetest.Requests("ok", 900))

	asked := measurements.New("http://"+store.Address, http.DefaultTransport)
	refused := func(dimension deviations.Dimension, name string, events float64) deviations.Tally {
		return deviations.Tally{Dimension: dimension, Name: name, Code: denied, Events: events}
	}
	for _, one := range []struct {
		name   string
		until  time.Time
		length time.Duration
		want   []deviations.Tally
	}{
		{"in the last hour", now, time.Hour, []deviations.Tally{
			refused(deviations.ActionType, "mail.send", 2),
			refused(deviations.Agent, agent, 3), refused(deviations.Agent, other, 2),
			refused(deviations.Component, "k11", 3),
			{Dimension: deviations.Component, Name: "k11", Code: broken, Events: 6},
			refused(deviations.Tool, "mail", 2),
		}},
		{"in the last five minutes", now, 5 * time.Minute, nil},
		{"yesterday", yesterday, time.Hour, []deviations.Tally{
			refused(deviations.Agent, agent, 4), refused(deviations.Component, "k11", 4),
		}},
		{"two days ago", yesterday.Add(-24 * time.Hour), time.Hour, nil},
	} {
		found, err := asked.Errors(t.Context(), one.until, one.length)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(found, func(a, b deviations.Tally) int {
			return cmp.Or(cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(a.Name, b.Name),
				cmp.Compare(a.Code, b.Code))
		})
		if !slices.Equal(found, one.want) {
			t.Errorf("%s: %+v, not %+v", one.name, found, one.want)
		}
		heard, err := asked.Heard(t.Context(), one.until, time.Hour)
		if err != nil || heard != (one.name != "two days ago") {
			t.Errorf("%s: units have reported: %t %v", one.name, heard, err)
		}
	}
}

func TestAnAnswerThatIsNoneIsAnError(t *testing.T) {
	for name, one := range map[string]struct {
		status       int
		answer, want string
	}{
		"refused":   {http.StatusBadRequest, `{"status":"error","error":"no such function"}`, "no such function"},
		"no JSON":   {http.StatusOK, "busy", "answer of k15-metrics"},
		"no number": {http.StatusOK, `{"data":{"result":[{"metric":{},"value":[1,"many"]}]}}`, "many"},
	} {
		store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(one.status)
			if _, err := w.Write([]byte(one.answer)); err != nil {
				t.Error(err)
			}
		}))
		defer store.Close()
		_, err := measurements.New(store.URL, http.DefaultTransport).Heard(t.Context(), time.Now(), time.Hour)
		if err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
