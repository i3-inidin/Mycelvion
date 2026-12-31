// Tests of the scope patterns the product brings.

package catalogue

import (
	"reflect"
	"testing"
)

func TestScopePatterns(t *testing.T) {
	catalogues, err := ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	knowledge, targets := []string{"Document", "KnowledgeSpace"}, []string{"Target"}
	for text, expected := range map[string]Cover{
		"knowledge":                  {Entities: knowledge},
		"space/contracts":            {Entities: knowledge, Space: "contracts"},
		"model":                      {Entities: []string{"Model"}},
		"personal/self":              {Entities: []string{"PersonalStore"}, Owner: Self},
		"target/hr.leave":            {Entities: targets, Kind: "hr.leave"},
		"calendar/self":              {Entities: targets, Kind: "calendar", Owner: Self},
		"calendar/free-busy":         {Entities: targets, Kind: "calendar.free-busy"},
		"ticket/self":                {Entities: targets, Kind: "ticket"},
		"absence/team":               {Entities: targets, Kind: "absence", Owner: Team},
		"hr.leave-request/self":      {Entities: targets, Kind: "hr.leave-request", Owner: Self},
		"hr.leave-request/requester": {Entities: targets, Kind: "hr.leave-request", Owner: "requester"},
	} {
		if cover, known := catalogues.Cover(text); !known || !reflect.DeepEqual(cover, expected) {
			t.Errorf("%s: %+v, %t", text, cover, known)
		}
	}
	for _, text := range []string{"", "*", "everything", "space/", "/self", "calendar", "knowledge/sales"} {
		if cover, known := catalogues.Cover(text); known {
			t.Errorf("%q covers %+v", text, cover)
		}
	}
}
