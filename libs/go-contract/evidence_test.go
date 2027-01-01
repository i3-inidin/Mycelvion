// Tests of the versions of evidence types, with a catalogue made for them.

package contract

import "testing"

func TestATypeHasTheVersionsThatK13Takes(t *testing.T) {
	catalogue := MustLoad([]byte(`{"types":[{"type":"f.access","version":2,"writers":["k03"],"fields":"now"}],
		"next":[{"type":"f.access","version":3,"writers":["k03"],"fields":"later"},
			{"type":"f.new","version":1,"writers":["k05"],"fields":"now"}],
		"schemas":{"$defs":{"now":{"maxProperties":0},"later":{"maxProperties":1}}}}`))
	written, known := catalogue.EvidenceType("f.access")
	if !known || written.Version != 2 || catalogue.NewestVersion("f.access") != 3 {
		t.Errorf("version %d is written, %d is the newest", written.Version, catalogue.NewestVersion("f.access"))
	}
	next, known := catalogue.EvidenceVersion("f.access", 3)
	if !known || next.CheckFields([]byte(`{"a":1}`)) != nil || written.CheckFields([]byte(`{"a":1}`)) == nil {
		t.Error("each version has its own fields")
	}
	if _, known := catalogue.EvidenceVersion("f.access", 1); known {
		t.Error("a version is known that the contract does not have")
	}
	// Nobody writes a new type yet.
	if _, known := catalogue.EvidenceType("f.new"); known || catalogue.NewestVersion("f.new") != 1 {
		t.Error("a type is written before its time")
	}
	if catalogue.NewestVersion("f.unknown") != 0 {
		t.Error("an unknown type has a version")
	}
}
