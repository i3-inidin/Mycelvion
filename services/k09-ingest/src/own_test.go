// Tests of what a connector asks before it delivers (K09 LLD part 2, 1).

package main

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// own asks for the source of the connector.
func (s *stage) own() (own ingest.Own) {
	s.t.Helper()
	if _, refused := s.call(connector, "getOwnSource", client.Input{}, &own); refused != nil {
		s.t.Fatalf("%s, %s", refused.Code, refused.Detail)
	}
	return own
}

func TestAConnectorLearnsItsSource(t *testing.T) {
	stage := start(t, wish{})
	before := stage.own()
	if before != (ingest.Own{
		ID: stage.source.ID, Standard: "graph", Mode: knowledge.TakenOver, Live: true, Changed: before.Changed,
	}) || time.Since(before.Changed.Time).Abs() > time.Minute {
		t.Errorf("own source %+v", before)
	}
	stage.source.Stopped, stage.source.Live = true, false
	stage.save()
	if now := stage.own(); !now.Stopped || now.Live || !now.Changed.After(before.Changed.Time) {
		t.Errorf("after a change %+v, before %+v", now, before)
	}
	_, refused := stage.call("k09-connector-mail", "getOwnSource", client.Input{}, nil)
	if refused == nil || refused.Code != "k09.invalid.not_found" {
		t.Errorf("a connector without a source is answered with %+v", refused)
	}
}

// held returns a page with one item that K09 has of the source.
func (s *stage) held(after wire.ID) []knowledge.Held {
	s.t.Helper()
	input := client.Input{
		Path: map[string]string{"source": string(s.source.ID)}, Query: url.Values{"limit": {"1"}},
	}
	if after != "" {
		input.Query.Set("after", string(after))
	}
	var page struct {
		Items []knowledge.Held `json:"items"`
	}
	if _, refused := s.call(connector, "listItems", input, &page); refused != nil {
		s.t.Fatalf("%s, %s", refused.Code, refused.Detail)
	}
	return page.Items
}

func TestAConnectorComparesItsSource(t *testing.T) {
	stage := start(t, wish{})
	if found := stage.held(""); len(found) != 0 {
		t.Errorf("at first there is %+v", found)
	}
	stage.must("Trips are free.", map[string]any{"source_version": "1"})
	hotels := stage.must("Hotels are not.", map[string]any{"external_id": "sites/7/hotels"})
	trips := stage.must("Trips cost money.", map[string]any{"source_version": "2"})
	first := stage.held("")
	if !slices.Equal(first, []knowledge.Held{{Object: trips.Object, Name: document, SourceVersion: "2"}}) {
		t.Errorf("the first page is %+v", first)
	}
	second := stage.held(trips.Object)
	if !slices.Equal(second, []knowledge.Held{{Object: hotels.Object, Name: "sites/7/hotels"}}) {
		t.Errorf("the second page is %+v", second)
	}
	if last := stage.held(hotels.Object); len(last) != 0 {
		t.Errorf("the last page is %+v", last)
	}
	// Whoever only knows new rights learns whether the content is still the same.
	if applied, refused := stage.changeRights(rights([]string{"sales"})); applied.SourceVersion != "2" {
		t.Errorf("the rights are answered with %+v, %+v", applied, refused)
	}
	path := map[string]string{"source": string(stage.source.ID)}
	_, refused := stage.call("k09-connector-mail", "listItems", client.Input{Path: path}, nil)
	if refused == nil || refused.Code != "k09.forbidden.source" {
		t.Errorf("another connector is answered with %+v", refused)
	}
}
