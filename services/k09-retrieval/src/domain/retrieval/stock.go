// What a question can reach: the sources of the area, and the items in them with their readers.

package retrieval

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// stock is what a reader can reach, as the metadata know it at one moment.
type stock struct {
	in     knowledge.Partition
	reader Reader
	// spaces are those that a question names; none stands for all.
	spaces []string
	// sources are those whose items the reader can reach, all is every source of the area.
	sources map[wire.ID]*origin
	all     map[wire.ID]knowledge.Source
	syncs   map[wire.ID]knowledge.Sync
	// rooms are the knowledge spaces whose statements the reader can reach.
	rooms   []knowledge.Space
	classes *catalogue.Catalogue
}

// origin is a source with what its connector reported.
type origin struct {
	knowledge.Source
	sync knowledge.Sync
}

// stock returns the sources and knowledge spaces that the token of the reader and the spaces of a question
// leave. A source that an administrator has stopped gives out nothing.
func (s *Service) stock(ctx context.Context, reader Reader, spaces []string) (*stock, error) {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return nil, err
	}
	in, err := s.Records.Partition(ctx, reader.Area)
	if err != nil {
		return nil, err
	}
	sources, err := s.Records.Sources(ctx, reader.Area)
	if err != nil {
		return nil, err
	}
	syncs, err := s.Records.Syncs(ctx, reader.Area)
	if err != nil {
		return nil, err
	}
	rooms, err := s.Records.Spaces(ctx, reader.Area)
	if err != nil {
		return nil, err
	}
	reached := &stock{
		in: in, reader: reader, spaces: spaces, sources: map[wire.ID]*origin{}, all: map[wire.ID]knowledge.Source{},
		syncs: syncs, classes: classes,
	}
	for _, room := range rooms {
		if reached.leadsInto(room.ID) {
			reached.rooms = append(reached.rooms, room)
		}
	}
	for _, source := range sources {
		reached.all[source.ID] = source
		if reached.leadsInto(source.Space) && !source.Stopped {
			reached.sources[source.ID] = &origin{source, syncs[source.ID]}
		}
	}
	return reached, nil
}

// leadsInto reports whether the token of the reader and their question lead into a knowledge space. The
// empty name stands for the sources that belong to none.
func (s *stock) leadsInto(space string) bool {
	inside := s.reader.Spaces == nil || slices.Contains(s.reader.Spaces, space)
	return inside && (len(s.spaces) == 0 || slices.Contains(s.spaces, space))
}

// indexed returns the sources whose items are in the indexes.
func (s *stock) indexed() []wire.ID {
	ids := []wire.ID{}
	for id, source := range s.sources {
		if source.Mode != knowledge.LiveOnly {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// told returns the knowledge spaces whose statements are in the indexes.
func (s *stock) told() []string {
	ids := []string{}
	for _, room := range s.rooms {
		ids = append(ids, room.ID)
	}
	slices.Sort(ids)
	return ids
}

// ready reports whether everything of a source should be in the indexes: its connector has delivered all
// of it once and still reports.
func (s *stock) ready(source *origin, now time.Time) bool {
	class, _ := source.DefaultClass(s.classes)
	return source.StateAt(now, source.sync, source.MaxAge(class)) == knowledge.Ready
}

// item is an object with everything that decides who may read it.
type item struct {
	knowledge.Object
	source *origin
	class  catalogue.Class
	// readers are those that somebody read last. Their version is not Object.Rights while the source has
	// reported a change that nobody has read yet.
	readers knowledge.Rights
}

// items returns those of the objects that the reader can reach at all.
func (s *Service) items(ctx context.Context, from *stock, ids []wire.ID) (map[wire.ID]*item, error) {
	objects, err := s.Records.Items(ctx, ids)
	if err != nil {
		return nil, err
	}
	readers, err := s.Records.LastRights(ctx, ids)
	if err != nil {
		return nil, err
	}
	found := map[wire.ID]*item{}
	for id, object := range objects {
		source, reached := from.sources[object.Source]
		if !reached || object.Area != from.in.Area {
			continue
		}
		class, known := source.ClassOf(object.Label, from.classes)
		if !known || class.LiveCheck == catalogue.LiveOnly {
			// K03 would refuse a question with it, so that nobody would get anything.
			s.Log.ErrorContext(ctx, "item has a data class nobody may keep", slog.String("id", string(id)))
			continue
		}
		found[id] = &item{object, source, class, readers[id]}
	}
	return found, nil
}

// id returns the object.
func (i *item) id() wire.ID { return i.ID }

// document returns the item as K03 decides about it. For an item whose rights have changed it names the
// readers from before: then only the source can still allow the reading, and nobody whom K03 denies gets
// that far.
func (i *item) document() decision.Resource {
	groups, persons := i.readers.Groups, i.readers.Persons
	if i.source.Mode == knowledge.Mapped {
		groups, persons = i.source.ReadersOf(i.Container), nil
	}
	attributes := map[string]any{
		"area": i.Area, "data_class": i.class.ID, "source": i.Source, "readers": groups, "reader_persons": persons,
	}
	if i.readers.Owner != "" {
		attributes["owner"] = i.readers.Owner
	}
	if i.source.Space != "" {
		// A delegation can be limited to a knowledge space.
		attributes["space"] = i.source.Space
	}
	return decision.Resource{Type: "Document", ID: string(i.ID), Attributes: attributes}
}

// rightsVersion returns the version of the rights that K03 decided with.
func (i *item) rightsVersion() int {
	if i.source.Mode == knowledge.Mapped {
		return i.source.MappingVersion
	}
	return i.readers.Version
}

// age returns how long ago the source last confirmed the rights of the item.
func (i *item) age(now time.Time) time.Duration {
	return max(0, now.Sub(i.source.sync.Confirmed(i.Confirmed)))
}

// current reports whether the rights that K09 has are enough to give the item out (ADR-0035). If not,
// only its source can say whether the person may read it.
func (i *item) current(now time.Time) bool {
	if i.readers.Version != i.Rights || i.age(now) > i.source.MaxAge(i.class) {
		return false
	}
	switch {
	case i.source.Mode == knowledge.Mapped || i.class.LiveCheck == catalogue.Never:
		return true
	case i.class.LiveCheck == catalogue.WhenAvailable:
		return !i.source.AsksLive()
	}
	return false
}

// trust returns whether the content of a revision counts as untrusted input (ADR-0037).
func (i *item) trust(mediaType string) knowledge.Trust {
	origin := knowledge.Origin{Container: i.Container, MediaType: mediaType, ExternalAuthor: i.ExternalAuthor}
	return i.source.TrustOf(origin, i.source.sync.OpenContainers)
}
