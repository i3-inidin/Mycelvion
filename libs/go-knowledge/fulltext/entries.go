// Entries: the form in which the index keeps them, and changes of many at once.

package fulltext

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/document"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lot is the number of changes in one request.
const lot = 500

// kept is the form in which the index keeps an entry.
type kept struct {
	document.Document
	// Current is false for a passage that others have replaced.
	Current bool `json:"current"`
}

// hit is an entry as the index returns it.
type hit struct {
	ID     wire.ID `json:"_id"`
	Source kept    `json:"_source"`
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

// entry returns the entry of a hit.
func (h hit) entry() knowledge.Entry { return h.Source.Entry(h.ID) }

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
