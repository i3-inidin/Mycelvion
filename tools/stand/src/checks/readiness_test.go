package checks

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestTheReadinessCheckHasToFindEveryUnitReady(t *testing.T) {
	const ready = `{"id": "R-01", "result": "pass"}`
	for _, each := range [][2]string{
		{ready, ""},
		{ready + `, {"id": "R-02", "result": "unknown", "to_do": "Set it up."}`, ""},
		{ready + `, {"id": "R-02", "result": "unknown"}`, "R-02 is unknown, and nobody learns"},
		{ready + `, {"id": "R-03", "result": "fail", "to_do": "Set it up."}`, "R-03 has failed"},
		{`{"id": "R-01", "result": "unknown", "to_do": "Start them."}`, "not found every unit ready"},
		{`{"id": "chain", "result": "pass"}`, "not found every unit ready"},
	} {
		items, expected := each[0], each[1]
		var report readiness
		if err := json.Unmarshal([]byte(`{"items": [`+items+`]}`), &report); err != nil {
			t.Fatal(err)
		}
		said := ""
		if err := report.faults(); err != nil {
			said = err.Error()
		}
		if (said == "") != (expected == "") || !strings.Contains(said, expected) {
			t.Errorf("%s: %q instead of %q", items, said, expected)
		}
	}
}
