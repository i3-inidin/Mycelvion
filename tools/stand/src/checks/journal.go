// What becomes of the journal of the key service when its database is put back (K18 LLD 4.6).

package checks

import (
	"context"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// journalLoss is what K18 says about a part of its journal that the evidence chain knows and its database does not.
type journalLoss struct {
	Instance string `json:"instance"`
	// Last is the last entry that is still there, and Known the last one that the evidence chain knows.
	Last  int64 `json:"last"`
	Known int64 `json:"known"`
}

// covers reports whether an entry of the journal is among the lost ones.
func (l journalLoss) covers(used journalEntry) bool {
	return l.Instance == used.Instance && l.Last < used.Sequence && used.Sequence <= l.Known
}

// usesKey uses a key and waits until the evidence chain knows that, so that an older database has less of the journal
// than the chain.
func (r *restoring) usesKey(ctx context.Context) (err error) {
	if r.used, err = r.journaled(ctx); err != nil {
		return err
	}
	return r.takenOver(ctx, r.used)
}

// admitted checks that K18 says what its database has lost, and begins another chain. If it went on with the old one,
// two entries would have the same place.
func (r *restoring) admitted(ctx context.Context) error {
	calls, err := r.client(ctx, "k18", evidenceContract, nil)
	if err != nil {
		return err
	}
	asking, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	err = until(asking, arriving, func() error {
		var answer struct {
			Entries []struct {
				Fields journalLoss `json:"fields"`
			} `json:"entries"`
		}
		_, err := calls.Call(asking, "searchEntries", client.Input{Query: url.Values{
			"type": {"k18.journal.loss"}, "from": {r.used.since.String()}, "limit": {"1000"},
		}}, &answer)
		if err != nil {
			return err
		}
		for _, each := range answer.Entries {
			if each.Fields.covers(r.used) {
				fmt.Printf("K18 says that it has lost the entries %d to %d of a chain of its journal\n",
					each.Fields.Last+1, each.Fields.Known)
				return nil
			}
		}
		return fmt.Errorf("K18 does not say that it has lost the entry %d of its journal %s",
			r.used.Sequence, r.used.Instance)
	})
	if err != nil {
		return err
	}
	return r.renamed(ctx)
}

// renamed checks that K18 uses a key in another chain of its journal than before.
func (r *restoring) renamed(ctx context.Context) error {
	before := r.used.Instance
	used, err := r.journaled(ctx)
	if err != nil {
		return err
	}
	if used.Instance == before {
		return fmt.Errorf("K18 goes on with the chain %s of its journal, whose end its database has lost", before)
	}
	r.used = used
	return nil
}
