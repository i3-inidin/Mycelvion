// Package knowledge is the model that the units of the knowledge layer share (K09 LLD 1.1 and 2):
// sources with their rules for rights and trust, and the knowledge spaces they belong to. It reaches no
// store; the packages below it do.
package knowledge

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Mode says where the readers of a source's items come from (ADR-0003, ADR-0023).
type Mode string

// The rights modes.
const (
	TakenOver Mode = "taken_over"
	Mapped    Mode = "mapped"
	LiveOnly  Mode = "live_only"
	RowOwner  Mode = "row_owner"
)

// Writers says who can write into a source (ADR-0037).
type Writers string

// The groups of writers.
const (
	Curated      Writers = "curated"
	Organisation Writers = "organisation"
	External     Writers = "external"
)

// Trust says whether content counts as untrusted input for an agent (I-07).
type Trust string

// The two kinds of content.
const (
	TrustInternal Trust = "internal"
	TrustExternal Trust = "external"
)

const (
	// everyContainer is the name in a mapping that stands for all containers that are not named.
	everyContainer = "*"
	// mappedAge is the maximum age of a mapped source that names none (K09 LLD 3.2).
	mappedAge = 7 * 24 * time.Hour
	// mail is the media type of a message, whose sender decides about its content.
	mail = "message/rfc822"
)

// unasked are the standards whose sources nobody can ask in the name of a person (K09 LLD 3.2).
var unasked = []string{"imap", "git", "s3", "files"}

// Settings is what an administrator can change about a source later. The JSON names are those of
// k09.retrieval.v1.
type Settings struct {
	Space string `json:"space,omitzero"`
	// Live says that the source is asked live where its connector can do so.
	Live bool `json:"live"`
	// Mapping has the reading groups of each container; only for Mapped.
	Mapping map[string][]string `json:"mapping,omitzero"`
	// OrganisationGroup stands for everybody when the source opens an item to the whole organisation.
	OrganisationGroup string `json:"organisation_group,omitzero"`
	// Labels names the system of sensitivity labels in the catalogue of K03.
	Labels           string        `json:"labels,omitzero"`
	DataClassDefault string        `json:"data_class_default,omitzero"`
	Writers          Writers       `json:"writers"`
	MaxRightsAge     wire.Duration `json:"max_rights_age,omitzero"`
}

// Source is a configured source.
type Source struct {
	ID       wire.ID   `json:"id"`
	Area     wire.Area `json:"area"`
	Name     string    `json:"name"`
	Standard string    `json:"standard"`
	// Connector is the only workload that delivers for the source.
	Connector string `json:"connector"`
	// IDM is the connection whose people the source names in its rights.
	IDM       string `json:"idm,omitzero"`
	Mode      Mode   `json:"rights_mode"`
	ConfigRef string `json:"config_ref,omitzero"`
	Settings

	// MappingVersion counts the mappings; it is the rights version of every item of a mapped source.
	MappingVersion int  `json:"-"`
	Stopped        bool `json:"-"`
	// Changed is when it was last changed.
	Changed time.Time `json:"-"`
	// Evidence is the entry about the last change.
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Check says what contradicts itself in a source or does not fit the catalogues of K03 (K09 LLD 2.4).
// The text is for the administrator.
func (s *Source) Check(classes *catalogue.Catalogue) error {
	if s.Mode == Mapped && len(s.Mapping) == 0 {
		return errors.New("rights_mode mapped needs a mapping")
	}
	if s.Mode != Mapped && len(s.Mapping) > 0 {
		return errors.New("only a source with rights_mode mapped has a mapping")
	}
	if s.Mode == TakenOver && s.IDM == "" {
		return errors.New("rights_mode taken_over needs the idm whose people the source names")
	}
	if s.Labels != "" && !classes.HasLabels(s.Labels) {
		return fmt.Errorf("labels: the catalogue has no mapping %s", s.Labels)
	}
	class, known := s.DefaultClass(classes)
	if !known {
		return fmt.Errorf("data_class_default: the catalogue has no data class %s", s.DataClassDefault)
	}
	if s.Mode == LiveOnly {
		return s.checkLive()
	}
	if class.LiveCheck == catalogue.LiveOnly {
		return fmt.Errorf("data_class_default: content of the class %s is never kept", class.ID)
	}
	if s.Mode == TakenOver && s.MaxRightsAge > class.MaxRightsAge {
		return fmt.Errorf("max_rights_age: longer than %s, the limit of the class %s", class.MaxRightsAge, class.ID)
	}
	return nil
}

// checkLive says why a source cannot be one that is only asked.
func (s *Source) checkLive() error {
	if slices.Contains(unasked, s.Standard) {
		return fmt.Errorf("rights_mode live_only: nobody can ask a source with the standard %s", s.Standard)
	}
	return nil
}

// DefaultClass returns the data class of an item without a label.
func (s *Source) DefaultClass(classes *catalogue.Catalogue) (catalogue.Class, bool) {
	if s.DataClassDefault == "" {
		return classes.Unlabelled(), true
	}
	return classes.Class(s.DataClassDefault)
}

// ClassOf returns the data class of an item with a sensitivity label. A label nobody can translate has
// none.
func (s *Source) ClassOf(label string, classes *catalogue.Catalogue) (catalogue.Class, bool) {
	if label == "" {
		return s.DefaultClass(classes)
	}
	return classes.Labelled(s.Labels, label)
}

// MaxAge returns how old the rights of an item may be. A source can only shorten the age of the data
// class (ADR-0035); a mapped one has its own, because its readers are looked up at the question.
func (s *Source) MaxAge(class catalogue.Class) time.Duration {
	own, limit := time.Duration(s.MaxRightsAge), time.Duration(class.MaxRightsAge)
	switch {
	case s.Mode == Mapped && own == 0:
		return mappedAge
	case s.Mode == Mapped || (own > 0 && own < limit):
		return own
	}
	return limit
}

// AsksLive reports whether the source is asked in the name of a person: an administrator wants it, and
// the standard of the source has a way for it.
func (s *Source) AsksLive() bool {
	return s.Live && !slices.Contains(unasked, s.Standard)
}

// ReadersOf returns the groups that the mapping gives a container.
func (s *Source) ReadersOf(container string) []string {
	if groups, named := s.Mapping[container]; named {
		return groups
	}
	return s.Mapping[everyContainer]
}

// Trust returns the trust of everything in the source, as far as the source alone decides it.
func (s *Source) Trust() Trust {
	if s.Writers == External || s.Standard == "imap" {
		return TrustExternal
	}
	return TrustInternal
}

// Origin is what a connector knows about who wrote an item.
type Origin struct {
	Container string
	MediaType string
	// ExternalAuthor is nil when the connector cannot tell.
	ExternalAuthor *bool
}

// TrustOf returns the trust of an item (ADR-0037). Open are the containers in which guests or anonymous
// links have access.
func (s *Source) TrustOf(item Origin, open []string) Trust {
	outside := s.Writers != Curated
	if item.ExternalAuthor != nil {
		outside = *item.ExternalAuthor
	}
	if outside || formatOf(item.MediaType) == mail || slices.Contains(open, item.Container) {
		return TrustExternal
	}
	return s.Trust()
}
