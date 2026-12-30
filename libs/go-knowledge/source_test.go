// Tests of the rules for sources: contradictions, data classes, age of rights, readers and trust.

package knowledge_test

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// classes returns the part of the shipped catalogue that sources need.
func classes(t *testing.T) *catalogue.Catalogue {
	t.Helper()
	read, err := catalogue.Read([]byte(`{"version": "0.9.0", "data_classes": [
  {"id": "public", "rank": 0, "max_rights_age": "PT24H", "live_check": "never"},
  {"id": "confidential", "rank": 2, "max_rights_age": "PT1H", "live_check": "when_available"},
  {"id": "personal-special", "rank": 4, "live_check": "live_only"}],
 "label_mapping": {"default_without_label": "confidential", "microsoft-purview": {"Public": "public"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// takenOver returns a source without contradictions.
func takenOver() knowledge.Source {
	return knowledge.Source{Mode: knowledge.TakenOver, IDM: "main", Settings: knowledge.Settings{
		Writers: knowledge.Organisation, Labels: "microsoft-purview",
	}}
}

func TestContradictionsAreNamed(t *testing.T) {
	shipped := classes(t)
	for part, change := range map[string]func(source *knowledge.Source){
		"needs a mapping": func(s *knowledge.Source) { s.Mode = knowledge.Mapped },
		"has a mapping":   func(s *knowledge.Source) { s.Mapping = map[string][]string{"*": {"staff"}} },
		"needs the idm":   func(s *knowledge.Source) { s.IDM = "" },
		"no mapping top":  func(s *knowledge.Source) { s.Labels = "top" },
		"no data class":   func(s *knowledge.Source) { s.DataClassDefault = "top" },
		"never kept":      func(s *knowledge.Source) { s.DataClassDefault = "personal-special" },
		"nobody can ask":  func(s *knowledge.Source) { s.Mode, s.Standard = knowledge.LiveOnly, "git" },
		"longer than PT1H": func(s *knowledge.Source) {
			s.MaxRightsAge = wire.Duration(2 * time.Hour)
		},
	} {
		source := takenOver()
		change(&source)
		if err := source.Check(shipped); err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("expected %q, got %v", part, err)
		}
	}
	for name, source := range map[string]knowledge.Source{
		"taken over": takenOver(),
		"live only":  {Mode: knowledge.LiveOnly, Settings: knowledge.Settings{DataClassDefault: "personal-special"}},
		"mapped": {Mode: knowledge.Mapped, Settings: knowledge.Settings{
			Mapping: map[string][]string{"*": {"staff"}}, MaxRightsAge: wire.Duration(30 * 24 * time.Hour),
		}},
	} {
		if err := source.Check(shipped); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLabelsAndDefaultsGiveTheClass(t *testing.T) {
	source, shipped := takenOver(), classes(t)
	if class, known := source.ClassOf("Public", shipped); !known || class.ID != "public" {
		t.Errorf("a known label gives %+v", class)
	}
	if class, known := source.ClassOf("Private", shipped); known {
		t.Errorf("an unknown label gives %+v", class)
	}
	if class, _ := source.ClassOf("", shipped); class.ID != "confidential" {
		t.Errorf("without a label %+v", class)
	}
	source.DataClassDefault = "public"
	if class, _ := source.ClassOf("", shipped); class.ID != "public" {
		t.Errorf("with a default of its own %+v", class)
	}
}

func TestASourceOnlyShortensTheAgeOfRights(t *testing.T) {
	class, _ := classes(t).Class("confidential")
	for name, wanted := range map[string]struct {
		mode knowledge.Mode
		own  time.Duration
		age  time.Duration
	}{
		"of the class": {knowledge.TakenOver, 0, time.Hour},
		"shorter":      {knowledge.TakenOver, time.Minute, time.Minute},
		"longer":       {knowledge.TakenOver, 2 * time.Hour, time.Hour},
		"mapped":       {knowledge.Mapped, 0, 7 * 24 * time.Hour},
		"mapped, own":  {knowledge.Mapped, 2 * time.Hour, 2 * time.Hour},
	} {
		source := knowledge.Source{Mode: wanted.mode}
		source.MaxRightsAge = wire.Duration(wanted.own)
		if age := source.MaxAge(class); age != wanted.age {
			t.Errorf("%s: %v", name, age)
		}
	}
}

func TestAMappingNamesTheReadersOfAContainer(t *testing.T) {
	source := knowledge.Source{}
	source.Mapping = map[string][]string{"hr": {"hr-staff"}, "*": {"all"}}
	if readers := source.ReadersOf("hr"); len(readers) != 1 || readers[0] != "hr-staff" {
		t.Errorf("named container: %v", readers)
	}
	if readers := source.ReadersOf("wiki"); len(readers) != 1 || readers[0] != "all" {
		t.Errorf("other container: %v", readers)
	}
	delete(source.Mapping, "*")
	if readers := source.ReadersOf("wiki"); len(readers) != 0 {
		t.Errorf("container nobody mapped: %v", readers)
	}
}

func TestOnlySomeStandardsAnswerLive(t *testing.T) {
	for standard, expected := range map[string]bool{
		"graph": true, "webdav": true, "odata": true, "rest": true, "mcp": true,
		"imap": false, "git": false, "s3": false, "files": false,
	} {
		source := knowledge.Source{Standard: standard}
		if source.AsksLive() {
			t.Errorf("%s: it is asked although nobody wants it", standard)
		}
		if source.Live = true; source.AsksLive() != expected {
			t.Errorf("%s: asked live: %v", standard, !expected)
		}
	}
}

func TestTrustFollowsWhoCanWrite(t *testing.T) {
	inside, outside := false, true
	message := knowledge.Origin{MediaType: "message/rfc822", ExternalAuthor: &inside}
	for name, wanted := range map[string]struct {
		writers  knowledge.Writers
		standard string
		item     knowledge.Origin
		trust    knowledge.Trust
	}{
		"editors":            {knowledge.Curated, "git", knowledge.Origin{}, "internal"},
		"editors, from afar": {knowledge.Curated, "git", knowledge.Origin{ExternalAuthor: &outside}, "external"},
		"staff":              {knowledge.Organisation, "graph", knowledge.Origin{ExternalAuthor: &inside}, "internal"},
		"staff, unknown":     {knowledge.Organisation, "graph", knowledge.Origin{}, "external"},
		"staff, guests":      {knowledge.Organisation, "graph", knowledge.Origin{"guests", "", &inside}, "external"},
		"staff, mail":        {knowledge.Organisation, "graph", message, "external"},
		"everybody":          {knowledge.External, "webdav", knowledge.Origin{ExternalAuthor: &inside}, "external"},
		"mailbox":            {knowledge.Curated, "imap", knowledge.Origin{ExternalAuthor: &inside}, "external"},
	} {
		source := knowledge.Source{Standard: wanted.standard, Settings: knowledge.Settings{Writers: wanted.writers}}
		if trust := source.TrustOf(wanted.item, []string{"guests"}); trust != wanted.trust {
			t.Errorf("%s: %s", name, trust)
		}
	}
}

func TestStateFollowsTheReportsOfTheConnector(t *testing.T) {
	now := time.Now()
	full := wire.At(now.Add(-time.Hour))
	source := knowledge.Source{}
	for wanted, sync := range map[knowledge.State]knowledge.Sync{
		knowledge.Configured: {},
		knowledge.Syncing:    {Reported: now},
		knowledge.Ready:      {Reported: now, LastFullSync: full},
		knowledge.Degraded:   {Reported: now.Add(-2 * time.Hour), LastFullSync: full},
	} {
		if state := source.StateAt(now, sync, time.Hour); state != wanted {
			t.Errorf("%s instead of %s", state, wanted)
		}
	}
	source.Stopped = true
	if state := source.StateAt(now, knowledge.Sync{Reported: now}, time.Hour); state != knowledge.Stopped {
		t.Errorf("a stopped source is %s", state)
	}
}

func TestACompleteSyncConfirmsEarlierRights(t *testing.T) {
	read := time.Now().Truncate(time.Millisecond)
	sync := knowledge.Sync{CompleteUntil: wire.At(read.Add(time.Hour))}
	if confirmed := sync.Confirmed(read); !confirmed.Equal(read.Add(time.Hour)) {
		t.Errorf("confirmed at %v", confirmed)
	}
	if confirmed := (knowledge.Sync{}).Confirmed(read); !confirmed.Equal(read) {
		t.Errorf("without a report %v", confirmed)
	}
}
