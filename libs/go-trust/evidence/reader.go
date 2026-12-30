// The entries a component has written itself. After a restore they tell what its database has lost.

package evidence

import (
	"context"
	"encoding/json/jsontext"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// page is the number of entries asked for in one call.
const page = 500

// Reader finds entries of the component (K13 LLD 5.1).
type Reader struct{ calls *client.Client }

// NewReader returns a reader. The client is one for Provider without tokens: with its certificate
// alone a component finds only its own entries.
func NewReader(calls *client.Client) *Reader {
	return &Reader{calls}
}

// Stored is an entry in the chain.
type Stored struct {
	Sequence uint64         `json:"sequence"`
	Leaf     wire.Hash      `json:"leaf"`
	Time     wire.Timestamp `json:"time"`
	// Fields has the fields of the type as a JSON object.
	Fields jsontext.Value `json:"fields"`
}

// Reference returns the place of the entry.
func (s Stored) Reference() wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: s.Sequence, Hash: s.Leaf}
}

// Each gives take every entry of a type since a time, in their order. It ends with the first error. The
// component asks for itself, also during the call of a person, whose token would find other entries.
func (r *Reader) Each(ctx context.Context, kind string, since time.Time, take func(entry Stored) error) error {
	ctx, end := callctx.OnOwnAccount(ctx)
	defer end()
	query := url.Values{"type": {kind}, "from": {wire.At(since).String()}, "limit": {strconv.Itoa(page)}}
	for {
		var found struct {
			Entries []Stored `json:"entries"`
			Next    *uint64  `json:"next_after"`
		}
		if _, err := r.calls.Call(ctx, "searchEntries", client.Input{Query: query}, &found); err != nil {
			return err
		}
		for _, entry := range found.Entries {
			if err := take(entry); err != nil {
				return err
			}
		}
		if found.Next == nil {
			return nil
		}
		query.Set("after", strconv.FormatUint(*found.Next, 10))
	}
}
