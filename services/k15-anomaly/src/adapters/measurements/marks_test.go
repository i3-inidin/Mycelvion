// Tests with the store for lines itself. The one for steps is played here, with the answers of its
// interface; the platform run in CI asks the real one.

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
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/drops"
)

const (
	noSteps  = `{"metrics":{"completedJobs":1}}`
	twoSteps = `{"series":[{"labels":[{"key":"resource.service.name","value":{"stringValue":"k09"}}],"value":2}]}`
)

// steps plays k15-traces with one answer and returns its address.
func steps(t *testing.T, status int, answer string) string {
	t.Helper()
	played := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked := r.URL.Query()
		if r.URL.Path != "/api/metrics/query" || !strings.Contains(asked.Get("q"), "span.dropped > 0") ||
			asked.Get("start") >= asked.Get("end") {
			t.Errorf("the store for steps is asked %s", r.URL)
		}
		w.WriteHeader(status)
		if _, err := w.Write([]byte(answer)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(played.Close)
	return played.URL
}

// place is a store that needs no proof of who asks.
func place(address string) measurements.Place {
	return measurements.Place{Address: address, Transport: http.DefaultTransport}
}

func TestTheMarksOfTheCollectorAreCountedPerUnit(t *testing.T) {
	store, now := storetest.StartLogs(t), time.Now()
	whole, marked := map[string]string{"code": "ok"}, map[string]string{"code": "ok", "dropped": "2"}
	store.Write(now.Add(-20*time.Minute), "k05", marked)
	store.Write(now.Add(-2*time.Minute), "k05", whole)
	store.Write(now.Add(-2*time.Minute), "k09-search", marked, whole, marked)
	store.Write(now.Add(-time.Minute), "k11", marked)

	marks := measurements.NewMarks(place("http://"+store.Address), place(steps(t, http.StatusOK, twoSteps)))
	found, err := marks.Dropped(t.Context(), now, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(found, func(a, b drops.Drop) int { return cmp.Compare(a.Unit, b.Unit) })
	expected := []drops.Drop{
		{Unit: "k09", Kind: drops.Step, Records: 2},
		{Unit: "k09-search", Kind: drops.Line, Records: 2},
		{Unit: "k11", Kind: drops.Line, Records: 1},
	}
	if !slices.Equal(found, expected) {
		t.Errorf("%+v, not %+v", found, expected)
	}
}

func TestOneStoreSaysWhatItKnowsWithoutTheOther(t *testing.T) {
	const (
		lines = `{"data":{"result":[{"metric":{"service_name":"k11"},"value":[1,"3"]}]}}`
		away  = "http://127.0.0.1:1"
	)
	played := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(lines)); err != nil {
			t.Error(err)
		}
	}))
	defer played.Close()
	line := drops.Drop{Unit: "k11", Kind: drops.Line, Records: 3}
	step := drops.Drop{Unit: "k09", Kind: drops.Step, Records: 2}
	for name, one := range map[string]struct {
		logs, traces string
		want         []drops.Drop
		fault        string
	}{
		"nothing is marked": {played.URL, steps(t, http.StatusOK, noSteps), []drops.Drop{line}, ""},
		"no lines":          {away, steps(t, http.StatusOK, twoSteps), []drops.Drop{step}, "ask k15-logs"},
		"no steps":          {played.URL, away, []drops.Drop{line}, "ask k15-traces"},
		"a part of the steps": {
			played.URL, steps(t, http.StatusOK, `{"status":"PARTIAL"}`), []drops.Drop{line}, "it is PARTIAL",
		},
		"a refused question": {
			played.URL, steps(t, http.StatusBadRequest, "parse error"), []drops.Drop{line}, "status 400: parse error",
		},
		"no JSON":  {played.URL, steps(t, http.StatusOK, "busy"), []drops.Drop{line}, "answer of k15-traces"},
		"no label": {played.URL, steps(t, http.StatusOK, `{"series":[{"value":1}]}`), []drops.Drop{line}, "0 labels"},
	} {
		found, err := measurements.NewMarks(place(one.logs), place(one.traces)).Dropped(
			t.Context(), time.Now(), 10*time.Minute)
		if !slices.Equal(found, one.want) {
			t.Errorf("%s: %+v, not %+v", name, found, one.want)
		}
		if (err == nil) != (one.fault == "") || err != nil && !strings.Contains(err.Error(), one.fault) {
			t.Errorf("%s: %v, not %q", name, err, one.fault)
		}
	}
}
