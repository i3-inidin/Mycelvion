// Entries: the form in which the index keeps them, and changes of many at once.

package fulltext

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lot is the number of changes in one request.
const lot = 500

// document is the form in which the index keeps an entry.
type document struct {
	Object   wire.ID `json:"object"`
	Source   wire.ID `json:"source"`
	Revision int     `json:"revision"`
	// Current is false for a passage that others have replaced.
	Current  bool   `json:"current"`
	Position int    `json:"position"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Page     int    `json:"page"`
	Path     string `json:"path"`
	Text     string `json:"text"`
	Title    string `json:"title"`
	Link     string `json:"link"`
	Language string `json:"language"`
}

// hit is an entry as the index returns it.
type hit struct {
	ID     wire.ID  `json:"_id"`
	Source document `json:"_source"`
}

// change is a change of one entry.
type change struct {
	verb    string
	passage wire.ID
	content any
}

// outcome is what became of the changes of a request.
type outcome struct {
	Errors bool `json:"errors"`
	Items  []map[string]struct {
		Status int `json:"status"`
		Error  struct {
			Type string `json:"type"`
		} `json:"error"`
	} `json:"items"`
}

// documentOf returns the form of an entry that searches find.
func documentOf(entry knowledge.Entry) document {
	passage := entry.Passage
	return document{
		Object: passage.Object, Source: entry.Source, Revision: passage.Revision, Current: true,
		Position: passage.Position, Start: passage.Start, End: passage.End, Page: passage.Page, Path: passage.Path,
		Text: passage.Text, Title: entry.Described.Title, Link: entry.Described.Link, Language: passage.Language,
	}
}

// entry returns the entry of a hit.
func (h hit) entry() knowledge.Entry {
	kept := h.Source
	return knowledge.Entry{
		Passage: knowledge.Passage{
			ID: h.ID, Object: kept.Object, Revision: kept.Revision, Position: kept.Position, Start: kept.Start,
			End: kept.End, Page: kept.Page, Path: kept.Path, Text: kept.Text, Language: kept.Language,
		},
		Described: knowledge.Description{Title: kept.Title, Link: kept.Link}, Source: kept.Source,
	}
}

// apply carries out changes in lots. With the answer to the last one every search sees all of them.
func (i *Index) apply(ctx context.Context, in knowledge.Partition, changes []change) error {
	for start := 0; start < len(changes); start += lot {
		end := min(start+lot, len(changes))
		path := place(in) + "/_bulk"
		if end == len(changes) {
			path += "?refresh=wait_for"
		}
		body, err := lines(changes[start:end])
		if err != nil {
			return i.program.Unusable(err)
		}
		answer, err := i.call(ctx, http.MethodPost, path, body, http.StatusOK)
		if err != nil {
			return err
		}
		if err := i.check(ctx, answer.Body); err != nil {
			return err
		}
	}
	return nil
}

// lines returns the changes in the form of the bulk interface: a line for each change and one for its
// content.
func lines(changes []change) ([]byte, error) {
	var body bytes.Buffer
	for _, wanted := range changes {
		for _, part := range []any{map[string]any{wanted.verb: map[string]any{"_id": wanted.passage}}, wanted.content} {
			if err := json.MarshalWrite(&body, part); err != nil {
				return nil, err
			}
			body.WriteByte('\n')
		}
	}
	return body.Bytes(), nil
}

// check finds the first change that the index did not make. What should be hidden may be missing.
func (i *Index) check(ctx context.Context, body []byte) error {
	var made outcome
	if err := json.Unmarshal(body, &made); err != nil {
		return i.program.Unusable(err)
	}
	if !made.Errors {
		return nil
	}
	for _, item := range made.Items {
		for verb, result := range item {
			missing := result.Status == http.StatusNotFound && verb != "index"
			if result.Status >= http.StatusMultipleChoices && !missing {
				return i.program.Refused(ctx, result.Status, result.Error.Type)
			}
		}
	}
	return nil
}
