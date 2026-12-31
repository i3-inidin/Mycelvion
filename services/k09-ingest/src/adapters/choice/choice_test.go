// Tests of which events let work begin again that no model was allowed to do.

package choice

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
)

func TestWhatOpensTheChoice(t *testing.T) {
	for _, step := range []struct {
		kind, data string
		opens      bool
		settles    time.Duration
	}{
		{"k10.model.changed", `{"model": "large", "state": "measuring"}`, true, 0},
		{"k10.model.changed", `{"model": "large", "state": "available"}`, true, 0},
		{"k10.model.changed", `{"model": "large", "state": "withdrawn"}`, false, 0},
		{"k10.model.quality", `{"model": "large"}`, false, 0},
		{"k10.provider.changed", `{"provider": "house", "state": "available"}`, true, 0},
		{"k10.provider.changed", `{"provider": "house", "state": "withdrawn"}`, false, 0},
		{"k10.provider.state", `{"provider": "house", "state": "closed"}`, false, 0},
		{"k10.rules.changed", `{"area": "sales", "revision": 2}`, true, 0},
		{"k04.admission.changed", `{"kind": "model", "state": "admitted"}`, true, settling},
		{"k04.admission.changed", `{"kind": "model", "state": "suspended"}`, false, settling},
		{"k04.admission.changed", `{"kind": "agent", "state": "admitted"}`, false, settling},
	} {
		opens, settles, err := opening(events.Event{Type: step.kind, Data: jsontext.Value(step.data)})
		if err != nil || opens != step.opens || (opens && settles != step.settles) {
			t.Errorf("%s %s: %v after %s, %v", step.kind, step.data, opens, settles, err)
		}
	}
	if _, _, err := opening(events.Event{Type: "k10.rules.changed", Data: jsontext.Value(`[]`)}); err == nil {
		t.Error("an event without data is taken")
	}
}
