// Rights: who may read an item, from the form of the source into that of K09 (LLD 3.2).

package ingest

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Rights are the rights of an item as its source names them, in the form of the contract.
type Rights struct {
	Mode   knowledge.Mode `json:"mode"`
	Groups []string       `json:"groups"`
	// Persons and Owner are subjects at the IDM of the source.
	Persons          []string       `json:"persons"`
	Owner            string         `json:"owner"`
	OrganisationWide bool           `json:"organisation_wide"`
	TakenAt          wire.Timestamp `json:"taken_at"`
	// Stale says that the rights have changed and nobody has read the new ones yet.
	Stale bool `json:"stale"`
}

// Applied says which rights apply to an item after a delivery, in the form of the contract
// (RightsResult).
type Applied struct {
	Version int `json:"rights_version"`
	Unknown int `json:"unknown_persons"`
	// SourceVersion is that of the content K09 has. When the source has another one, its connector delivers
	// the item.
	SourceVersion string `json:"source_version,omitzero"`
	// Evidence is there when the rights are new.
	Evidence *wire.EvidenceRef `json:"evidence,omitzero"`
}

// readers are the rights of an item in the form of K09.
type readers struct {
	knowledge.Rights
	// confirmed is when the source said so.
	confirmed time.Time
	// unknown is how many of the people K02 does not know.
	unknown int
}

// rightsEntry has the fields of the evidence type w.rights.
type rightsEntry struct {
	Original  wire.ID        `json:"original"`
	Version   int            `json:"rights_version"`
	Stale     bool           `json:"stale"`
	Readers   wire.Hash      `json:"readers_hash"`
	Confirmed wire.Timestamp `json:"confirmed"`
}

// readers turns the rights that a source names into those that K09 keeps. An item of a mapped source has
// none, because the mapping decides at the moment of a question.
func (s *Service) readers(ctx context.Context, source *knowledge.Source, named Rights) (readers, error) {
	// A clock that is ahead must not make rights last longer.
	found := readers{Rights: knowledge.NewRights(nil, nil, ""), confirmed: wire.Now().Time}
	if !named.TakenAt.IsZero() && named.TakenAt.Before(found.confirmed) {
		found.confirmed = named.TakenAt.Time
	}
	switch {
	case named.Mode != source.Mode:
		return found, s.invalid("rights.mode: the source is configured as " + string(source.Mode))
	case source.Mode == knowledge.Mapped && named.names():
		return found, s.invalid("rights: the mapping of the source decides; an item has none of its own")
	case source.Mode == knowledge.Mapped:
		return found, nil
	case named.Stale:
		found.Stale = true
		return found, nil
	}
	groups := slices.Clone(named.Groups)
	if named.OrganisationWide && source.OrganisationGroup != "" {
		groups = append(groups, source.OrganisationGroup)
	}
	subjects := slices.Clone(named.Persons)
	if named.Owner != "" {
		subjects = append(subjects, named.Owner)
	}
	slices.Sort(subjects)
	subjects = slices.Compact(subjects)
	people, err := s.People.Resolve(ctx, source.IDM, subjects)
	if err != nil {
		return found, err
	}
	var persons []wire.Pseudonym
	for _, subject := range named.Persons {
		if person, known := people[subject]; known {
			persons = append(persons, person)
		}
	}
	found.Rights = knowledge.NewRights(groups, persons, people[named.Owner])
	found.unknown = len(subjects) - len(people)
	return found, nil
}

// names reports whether the rights say anything besides their mode.
func (r Rights) names() bool {
	return len(r.Groups)+len(r.Persons) > 0 || r.Owner != "" || r.OrganisationWide || r.Stale
}

// after returns the rights that apply once a source has named some, and whether they are a new version.
// The same rights only confirm the current ones. Rights that were read before the current ones change
// nothing: otherwise a delivery that comes late could give back what was taken away.
func (r readers) after(now state) (applied knowledge.Rights, isNew bool, err error) {
	if now.source.Mode == knowledge.Mapped {
		return knowledge.Rights{}, false, nil
	}
	applied = r.Rights
	if now.rights == nil {
		applied.Version = 1
		return applied, true, nil
	}
	old, err := now.rights.Hash()
	if err != nil {
		return applied, false, err
	}
	wanted, err := r.Hash()
	if err != nil || wanted == old || r.confirmed.Before(now.object.Confirmed) {
		return *now.rights, false, err
	}
	applied.Version = now.rights.Version + 1
	return applied, true, nil
}

// entry returns the evidence for a new version of the rights.
func (r readers) entry(object wire.ID, version int) (evidence.Entry, error) {
	hash, err := r.Hash()
	return evidence.Entry{Type: "w.rights", Fields: rightsEntry{
		object, version, r.Stale, hash, wire.At(r.confirmed),
	}}, err
}

// ChangeRights keeps the rights of an item that K09 has.
func (s *Service) ChangeRights(
	ctx context.Context, connector string, source wire.ID, name string, named Rights,
) (applied *Applied, err error) {
	err = s.repeat(func() error {
		var before state
		err := s.Records.Read(ctx, func(ctx context.Context) (err error) {
			before, err = s.state(ctx, connector, source, name)
			return err
		})
		if err != nil {
			return err
		}
		if before.object == nil {
			return s.Problems.New("invalid.not_found")
		}
		wanted, err := s.readers(ctx, before.source, named)
		if err != nil {
			return err
		}
		return s.Records.Write(ctx, func(ctx context.Context) error {
			now, err := s.hold(ctx, connector, before, name)
			if err == nil {
				applied, err = s.applyRights(ctx, now, wanted)
			}
			return err
		})
	})
	return applied, err
}

// applyRights carries out a change of nothing but the rights.
func (s *Service) applyRights(ctx context.Context, now state, wanted readers) (*Applied, error) {
	rights, isNew, err := wanted.after(now)
	if err != nil {
		return nil, err
	}
	object := *now.object
	applied := &Applied{
		Version: version(now.source, rights), Unknown: wanted.unknown, SourceVersion: now.revision.SourceVersion,
	}
	if isNew {
		entry, err := wanted.entry(object.ID, rights.Version)
		if err != nil {
			return nil, err
		}
		written, err := s.Chain.WriteAll(ctx, []evidence.Entry{entry})
		if err != nil {
			return nil, err
		}
		rights.Evidence, applied.Evidence, object.Rights = written[0], &written[0], rights.Version
		if err := s.Records.SaveRights(ctx, object.ID, rights); err != nil {
			return nil, err
		}
	}
	object.Confirmed = later(object.Confirmed, wanted.confirmed)
	return applied, s.Records.SaveObject(ctx, object)
}

// version returns the version of the rights of an item as others see it. For a mapped source it is that
// of the mapping.
func version(source *knowledge.Source, rights knowledge.Rights) int {
	if source.Mode == knowledge.Mapped {
		return source.MappingVersion
	}
	return rights.Version
}

// later returns the later of two times.
func later(one, other time.Time) time.Time {
	if other.After(one) {
		return other
	}
	return one
}
