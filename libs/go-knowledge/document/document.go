// Package document has the form in which both indexes keep a passage and what people see of its item.
package document

import (
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Document is an entry without the ID of its passage, under which an index keeps it.
type Document struct {
	Object wire.ID `json:"object"`
	// Source belongs to the passage of an item, Space to a statement.
	Source   wire.ID `json:"source,omitzero"`
	Space    string  `json:"space,omitzero"`
	Revision int     `json:"revision"`
	Position int     `json:"position"`
	Start    int     `json:"start"`
	End      int     `json:"end"`
	Page     int     `json:"page"`
	Path     string  `json:"path"`
	Text     string  `json:"text"`
	Title    string  `json:"title"`
	Link     string  `json:"link"`
	Language string  `json:"language"`
}

// Of returns the form of an entry.
func Of(entry knowledge.Entry) Document {
	passage := entry.Passage
	return Document{
		Object: passage.Object, Source: entry.Source, Space: entry.Space, Revision: passage.Revision,
		Position: passage.Position, Start: passage.Start, End: passage.End, Page: passage.Page, Path: passage.Path,
		Text: passage.Text, Title: entry.Described.Title, Link: entry.Described.Link, Language: passage.Language,
	}
}

// Entry returns the entry of the passage with this ID.
func (d Document) Entry(passage wire.ID) knowledge.Entry {
	return knowledge.Entry{
		Passage: knowledge.Passage{
			ID: passage, Object: d.Object, Revision: d.Revision, Position: d.Position, Start: d.Start, End: d.End,
			Page: d.Page, Path: d.Path, Text: d.Text, Language: d.Language,
		},
		Described: knowledge.Description{Title: d.Title, Link: d.Link}, Source: d.Source, Space: d.Space,
	}
}
