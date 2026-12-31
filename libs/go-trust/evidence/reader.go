// The entries a component has written itself. After a restore they tell what its database has lost, and
// for a run what the component has done or decided in it.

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
	// Epoch is that of the tree in which Sequence counts, or zero when K13 does not say it (K13 LLD 6.1).
	Epoch    uint64         `json:"epoch"`
	Sequence uint64         `json:"sequence"`
	Run      wire.ID        `json:"run"`
	Leaf     wire.Hash      `json:"leaf"`
	Time     wire.Timestamp `json:"time"`
	// Area, Principal and Actor are those of the token with which the entry was written.
	Area      wire.Area      `json:"area"`
	Principal wire.Pseudonym `json:"principal"`
	Actor     wire.Pseudonym `json:"actor"`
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
	return r.each(ctx, url.Values{"type": {kind}, "from": {wire.At(since).String()}}, take)
}

// After gives take every entry of a type that follows an entry, in their order, or all of them when there is
// none. So a component that has read them once learns with one short question what has been added. It ends
// with the first error, also when the epoch of that entry is not the current one.
func (r *Reader) After(ctx context.Context, kind string, last *Stored, take func(entry Stored) error) error {
	// A component that names no run has to name a time. Here only the place counts, not a clock.
	query := url.Values{"type": {kind}, "from": {wire.At(time.Unix(0, 0)).String()}}
	if last != nil {
		query.Set("after", strconv.FormatUint(last.Sequence, 10))
	}
	if last != nil && last.Epoch > 0 {
		query.Set("epoch", strconv.FormatUint(last.Epoch, 10))
	}
	return r.each(ctx, query, take)
}

// OfRun gives take every entry of a type in a run, in their order. It begins at a place in the chain, so
// that a long run can be read in parts, and ends with the first error.
func (r *Reader) OfRun(
	ctx context.Context, run wire.ID, kind string, from uint64, take func(entry Stored) error,
) error {
	query := url.Values{"run": {string(run)}, "type": {kind}}
	if from > 0 {
		query.Set("after", strconv.FormatUint(from-1, 10))
	}
	return r.each(ctx, query, take)
}

// each gives take what a search finds, page by page. Somebody can be behind the run, but the component
// reads for itself: K13 decides by its certificate.
func (r *Reader) each(ctx context.Context, query url.Values, take func(entry Stored) error) error {
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	query.Set("limit", strconv.Itoa(page))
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
