// Deliveries: how an item becomes a part of the metadata, its proof first (LLD 3.1).

package ingest

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// tidyTime bounds the removal of an original that nobody needs.
const tidyTime = 10 * time.Second

// delivery is an item that is ready to become a part of the metadata.
type delivery struct {
	before   state
	object   knowledge.Object
	revision knowledge.Revision
	readers  readers
	// class is the data class that the item has now.
	class string
	// isNew says that the content is new; the store has its original already.
	isNew bool
}

// itemEntry has the fields of the evidence type w.ingest.
type itemEntry struct {
	Source    wire.ID        `json:"source"`
	Original  wire.ID        `json:"original"`
	Revision  int            `json:"revision"`
	Content   wire.Hash      `json:"content_hash"`
	Mode      knowledge.Mode `json:"rights_mode"`
	Rights    int            `json:"rights_version"`
	DataClass string         `json:"data_class"`
}

// next returns the object and the revision of an item as they will be after its delivery.
func (s state) next(item Item, isNew bool) (knowledge.Object, knowledge.Revision) {
	object := knowledge.Object{ID: wire.NewID(), Source: s.source.ID, Area: s.source.Area, Name: item.Name}
	revision := knowledge.Revision{}
	if s.object != nil {
		object = *s.object
	}
	if isNew {
		object.Revision++
	} else {
		revision = *s.revision
	}
	object.Container, object.Label, object.ExternalAuthor = item.Container, item.Label, item.ExternalAuthor
	revision.Object, revision.Number = object.ID, object.Revision
	revision.MediaType, revision.Language = item.MediaType, item.Language
	revision.SourceVersion, revision.Modified = item.SourceVersion, item.Modified.Time
	return object, revision
}

// renewed reports whether something has changed that the indexes hold.
func (d *delivery) renewed() bool {
	return d.isNew || d.before.object.Described != d.object.Described ||
		d.before.revision.MediaType != d.revision.MediaType || d.before.revision.Language != d.revision.Language
}

// changed reports whether something has changed that has to be proven. That the source has touched an item
// without changing it does not count.
func (d *delivery) changed() bool {
	if d.renewed() {
		return true
	}
	old, now := d.before.object.ExternalAuthor, d.object.ExternalAuthor
	return d.before.object.Container != d.object.Container || d.before.object.Label != d.object.Label ||
		(old == nil) != (now == nil) || (old != nil && *old != *now)
}

// apply makes an item a part of the metadata, its proof first.
func (s *Service) apply(ctx context.Context, connector string, next *delivery) (*Taken, error) {
	now, err := s.hold(ctx, connector, next.before, next.object.Name)
	if err != nil {
		return nil, err
	}
	rights, newRights, err := next.readers.after(now)
	if err != nil {
		return nil, err
	}
	next.object.Rights, next.object.Confirmed = rights.Version, next.readers.confirmed
	if now.object != nil {
		next.object.Confirmed = later(now.object.Confirmed, next.readers.confirmed)
	}
	taken := &Taken{
		Object: next.object.ID, Revision: next.object.Revision, Rights: version(now.source, rights),
		DataClass: next.class, Indexed: knowledge.HasText(next.revision.MediaType),
		Unknown: next.readers.unknown, New: next.isNew,
	}
	var added *knowledge.Rights
	if newRights {
		added = &rights
	}
	if taken.Evidence, err = s.prove(ctx, next, taken.Rights, added); err != nil {
		return nil, err
	}
	return taken, s.save(ctx, next, added)
}

// prove writes an entry about the item and one about its rights, each only when something is new. It
// returns the entry that says most about the item now.
func (s *Service) prove(
	ctx context.Context, next *delivery, version int, added *knowledge.Rights,
) (wire.EvidenceRef, error) {
	var entries []evidence.Entry
	changed := next.changed()
	if changed {
		entries = append(entries, evidence.Entry{Type: "w.ingest", Fields: itemEntry{
			next.object.Source, next.object.ID, next.object.Revision, next.revision.Content, next.before.source.Mode,
			version, next.class,
		}})
	}
	if added != nil {
		entry, err := next.readers.entry(next.object.ID, added.Version)
		if err != nil {
			return wire.EvidenceRef{}, err
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return next.object.Evidence, nil
	}
	written, err := s.Chain.WriteAll(ctx, entries)
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	if changed {
		next.object.Evidence, next.revision.Evidence = written[0], written[0]
	}
	if added != nil {
		added.Evidence = written[len(written)-1]
	}
	return written[0], nil
}

// save stores what a delivery has changed, has the text derived when it has to be, and tells the other
// components about new content.
func (s *Service) save(ctx context.Context, next *delivery, added *knowledge.Rights) error {
	object, revision := next.object, next.revision
	if err := s.Records.SaveObject(ctx, object); err != nil {
		return err
	}
	if err := s.Records.SaveRevision(ctx, revision); err != nil {
		return err
	}
	if added != nil {
		if err := s.Records.SaveRights(ctx, object.ID, *added); err != nil {
			return err
		}
	}
	if next.renewed() {
		if err := s.Records.Order(ctx, knowledge.Derive, object.ID, object.Revision); err != nil {
			return err
		}
	}
	if !next.isNew {
		return nil
	}
	return s.Journal.Announce(ctx, "k09.original.ingested", map[string]any{
		"object": object.ID, "revision": object.Revision, "area": object.Area, "content_hash": revision.Content,
		"evidence": object.Evidence,
	})
}

// discard removes the original of a delivery that did not become a part of the metadata. When that fails
// it stays in the store, but its key is nowhere, so nobody can open it.
func (s *Service) discard(ctx context.Context, next *delivery) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tidyTime)
	defer cancel()
	if err := s.Originals.Remove(ctx, next.revision.Place); err != nil {
		s.Log.Warn("an original without an item stays in the store", "id", next.object.ID, "error", err)
	}
}
