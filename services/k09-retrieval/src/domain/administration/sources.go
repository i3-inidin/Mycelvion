// Sources: new ones, changes, and how administrators see them.

package administration

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Wish is what an administrator wants to change about a source, in the form of the contract
// (SourceChange). A member that is nil keeps its value.
type Wish struct {
	Space             *string             `json:"space"`
	Live              *bool               `json:"live"`
	Mapping           map[string][]string `json:"mapping"`
	OrganisationGroup *string             `json:"organisation_group"`
	Labels            *string             `json:"labels"`
	DataClassDefault  *string             `json:"data_class_default"`
	Writers           *knowledge.Writers  `json:"writers"`
	// Trust follows from the writers; a wish for another one is a contradiction (ADR-0037).
	Trust        knowledge.Trust `json:"trust"`
	MaxRightsAge *wire.Duration  `json:"max_rights_age"`
	// Remove names settings that the source loses.
	Remove  []string `json:"remove"`
	Stopped *bool    `json:"stopped"`
}

// New is a source that is to be set up, in the form of the contract (SourceNew).
type New struct {
	Name      string         `json:"name"`
	Standard  string         `json:"standard"`
	Connector string         `json:"connector"`
	Area      wire.Area      `json:"area"`
	IDM       string         `json:"idm"`
	Mode      knowledge.Mode `json:"rights_mode"`
	ConfigRef string         `json:"config_ref"`
	Wish
}

// Configured is a source as administrators see it, in the form of the contract (Source): with what
// follows from its settings and from the reports of its connector.
type Configured struct {
	knowledge.Source
	Trust    knowledge.Trust `json:"trust"`
	State    knowledge.State `json:"state"`
	LastSync wire.Timestamp  `json:"last_sync,omitzero"`
	LeftOut  int             `json:"left_out,omitzero"`
}

// sourceEntry has the fields of the evidence type k09.source. The hash covers all settings of the
// source, so that a configuration can be proven later (K09 LLD 2.4).
type sourceEntry struct {
	Source   wire.ID           `json:"source"`
	Change   string            `json:"change"`
	Standard string            `json:"standard"`
	Mode     knowledge.Mode    `json:"rights_mode"`
	Settings wire.Hash         `json:"mapping_hash"`
	Writers  knowledge.Writers `json:"writers"`
}

// Describe returns a source as administrators see it now.
func Describe(source knowledge.Source, sync knowledge.Sync, classes *catalogue.Catalogue) Configured {
	class, _ := source.DefaultClass(classes)
	described := Configured{
		Source: source, Trust: source.Trust(), State: source.StateAt(time.Now(), sync, source.MaxAge(class)),
		LeftOut: sync.LeftOut,
	}
	if !sync.Reported.IsZero() {
		described.LastSync = wire.At(sync.Reported)
	}
	return described
}

// AddSource sets up a source with a new ID in an area.
func (s *Service) AddSource(ctx context.Context, area wire.Area, id wire.ID, wanted New) (*Configured, error) {
	if wanted.Area != area {
		return nil, s.unfit("area: it is not that of the token")
	}
	if wanted.Mode == knowledge.RowOwner {
		return nil, s.Problems.New("unavailable.not_built", problem.WithDetail("rights_mode row_owner"))
	}
	source := knowledge.Source{
		ID: id, Area: area, Name: wanted.Name, Standard: wanted.Standard, Connector: wanted.Connector,
		IDM: wanted.IDM, Mode: wanted.Mode, ConfigRef: wanted.ConfigRef, MappingVersion: 1,
		Settings: knowledge.Settings{Live: true, Writers: knowledge.External},
	}
	wanted.apply(&source)
	classes, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.fit(ctx, &source, wanted.Wish, classes); err != nil {
		return nil, err
	}
	if other, err := s.Records.SourceNamed(ctx, area, source.Name); err != nil || other != nil {
		return nil, s.taken("name", err)
	}
	if other, err := s.Records.SourceOf(ctx, source.Connector); err != nil || other != nil {
		return nil, s.taken("connector", err)
	}
	added := Describe(source, knowledge.Sync{}, classes)
	return &added, s.keep(ctx, &added, "configured", true)
}

// ChangeSource changes a source of an area. A wish that changes nothing leaves everything as it is. A
// source can always be stopped, also one that does not fit the catalogue any more.
func (s *Service) ChangeSource(ctx context.Context, area wire.Area, id wire.ID, wish Wish) (*Configured, error) {
	classes, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	before, err := s.Records.Source(ctx, id)
	if err != nil {
		return nil, err
	}
	if before == nil || before.Area != area {
		return nil, s.Problems.New("invalid.not_found")
	}
	source := *before
	wish.apply(&source)
	if !source.Stopped || !same(before.Settings, source.Settings) {
		if err := s.fit(ctx, &source, wish, classes); err != nil {
			return nil, err
		}
	}
	sync, err := s.Records.Sync(ctx, id)
	if err != nil {
		return nil, err
	}
	kind := kindOf(before, &source)
	if kind == "" {
		unchanged := Describe(source, sync, classes)
		return &unchanged, nil
	}
	if !same(before.Mapping, source.Mapping) {
		source.MappingVersion++
	}
	changed := Describe(source, sync, classes)
	return &changed, s.keep(ctx, &changed, kind, changed.State != Describe(*before, sync, classes).State)
}

// kindOf names what has changed about a source in the words of the evidence type; empty is nothing.
// Stopping and starting count before all else.
func kindOf(before, now *knowledge.Source) string {
	switch {
	case now.Stopped && !before.Stopped:
		return "stopped"
	case before.Stopped && !now.Stopped:
		return "started"
	case !same(before.Mapping, now.Mapping):
		return "mapping_changed"
	case !same(before.Settings, now.Settings):
		return "changed"
	}
	return ""
}

// apply changes a source as wished.
func (w *Wish) apply(source *knowledge.Source) {
	set(&source.Space, w.Space)
	set(&source.Live, w.Live)
	set(&source.OrganisationGroup, w.OrganisationGroup)
	set(&source.Labels, w.Labels)
	set(&source.DataClassDefault, w.DataClassDefault)
	set(&source.Writers, w.Writers)
	set(&source.MaxRightsAge, w.MaxRightsAge)
	set(&source.Stopped, w.Stopped)
	if w.Mapping != nil {
		source.Mapping = w.Mapping
	}
	if len(source.Mapping) == 0 {
		source.Mapping = nil
	}
	for _, name := range w.Remove {
		switch name {
		case "space":
			source.Space = ""
		case "organisation_group":
			source.OrganisationGroup = ""
		case "labels":
			source.Labels = ""
		case "data_class_default":
			source.DataClassDefault = ""
		case "max_rights_age":
			source.MaxRightsAge = 0
		}
	}
}

// given returns the settings that a wish sets and could also remove.
func (w *Wish) given() []string {
	return slices.DeleteFunc([]string{
		named("space", w.Space), named("organisation_group", w.OrganisationGroup), named("labels", w.Labels),
		named("data_class_default", w.DataClassDefault), named("max_rights_age", w.MaxRightsAge),
	}, func(name string) bool { return name == "" })
}

// begin returns the catalogue for a change and keeps other changes away until this one has ended.
func (s *Service) begin(ctx context.Context) (*catalogue.Catalogue, error) {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return nil, err
	}
	return classes, s.Records.Administer(ctx)
}

// fit returns an error when a source cannot be as it is wished.
func (s *Service) fit(
	ctx context.Context, source *knowledge.Source, wish Wish, classes *catalogue.Catalogue,
) error {
	for _, name := range wish.given() {
		if slices.Contains(wish.Remove, name) {
			return s.unfit(name + ": it is both given and removed")
		}
	}
	if wish.Trust != "" && wish.Trust != source.Trust() {
		return s.unfit("trust: it follows from writers and standard and is " + string(source.Trust()))
	}
	if err := source.Check(classes); err != nil {
		return s.unfit(err.Error())
	}
	if source.Space == "" {
		return nil
	}
	space, err := s.Records.Space(ctx, source.Area, source.Space)
	if err == nil && space == nil {
		err = s.unfit("space: the area has no knowledge space " + source.Space)
	}
	return err
}

// keep proves a change, stores it and tells the other components when the state has changed. The entry
// comes first: without it nothing takes effect (I-03).
func (s *Service) keep(ctx context.Context, source *Configured, change string, announce bool) error {
	settings, err := hashOf(source.Settings)
	if err != nil {
		return err
	}
	source.Evidence, err = s.Chain.Write(ctx, evidence.Entry{Type: "k09.source", Fields: sourceEntry{
		source.ID, change, source.Standard, source.Mode, settings, source.Writers,
	}})
	if err != nil {
		return err
	}
	if err := s.Records.SaveSource(ctx, source.Source); err != nil {
		return err
	}
	if !announce {
		return nil
	}
	return s.Journal.Announce(ctx, "k09.source.state", map[string]any{"source": source.ID, "state": source.State})
}

// unfit refuses a configuration and says why.
func (s *Service) unfit(detail string) error {
	return s.Problems.New("invalid.source", problem.WithDetail(detail))
}

// taken returns the error of a search for another source with the same name or connector, or says that
// there is one.
func (s *Service) taken(member string, err error) error {
	if err != nil {
		return err
	}
	return s.unfit(member + ": another source has it")
}

// set changes a setting when the wish has a value for it.
func set[T any](setting, value *T) {
	if value != nil {
		*setting = *value
	}
}

// named returns the name of a setting when the wish has a value for it.
func named[T any](name string, value *T) string {
	if value == nil {
		return ""
	}
	return name
}
