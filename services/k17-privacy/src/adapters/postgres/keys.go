// The orders to K18 to destroy the keys of a person (K17 LLD 3.4).

package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	saveKey = `INSERT INTO data_request_key (request, purpose, year, class, process, state, asked, certificate)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (request, purpose, year, class, process) DO UPDATE SET state = excluded.state,
  asked = excluded.asked, certificate = excluded.certificate`

	// turn bounds how long K17 gives orders to K18 in one round; the next round goes on. The database ends
	// a transaction in which nothing happens for 30 seconds.
	turn = 10 * time.Second
)

// Destroyer has a ring of a person destroyed and writes the answer into the order; rings.Rings does. The
// time is when K17 has looked for legal holds.
type Destroyer interface {
	Destroy(ctx context.Context, person wire.Pseudonym, order *requests.Key, checked time.Time) error
}

// Beginning says when the evidence chain of the installation began, or the zero time if nobody knows; chain.Chain does.
type Beginning interface {
	Began(ctx context.Context) (time.Time, error)
}

// keyRow is an order as it is stored.
type keyRow struct {
	Purpose     string                `json:"purpose"`
	Year        int                   `json:"year"`
	Class       string                `json:"class"`
	Process     wire.ID               `json:"process"`
	State       requests.KeyState     `json:"state"`
	Asked       *time.Time            `json:"asked"`
	Certificate *requests.Certificate `json:"certificate"`
}

// destroy gives K18 the orders of an erasure that every holder has confirmed. Held are the holders whose
// data a legal hold keeps, and checked is when K17 has looked. It says whether something has changed: what
// K18 has done counts even if it does not answer any more after that.
func (r *Requests) destroy(
	ctx context.Context, request *requests.Request, held []string, checked time.Time,
) (bool, error) {
	if !request.Destroys() {
		return false, nil
	}
	holders, err := r.keepers(ctx, request.Kind)
	if err != nil {
		return false, err
	}
	before, end := slices.Clone(request.Keys), time.Now().Add(turn)
	var failure error
	for _, order := range request.Orders(holders, held, checked) {
		if time.Now().After(end) {
			break
		}
		if failure = r.Keys.Destroy(ctx, request.Subject, order, checked); failure != nil {
			break
		}
	}
	return !slices.Equal(before, request.Keys), failure
}

// keepers returns the holders with the rings that a person can have. Only an erasure names rings. When K13 does not
// answer, nothing is named: a year that is missing would leave a ring that nobody destroys.
func (r *Requests) keepers(ctx context.Context, kind requests.Kind) ([]requests.Holder, error) {
	if kind != requests.Erasure {
		return r.Holders, nil
	}
	began, err := r.Beginning.Began(ctx)
	if err != nil {
		return nil, err
	}
	if began.After(r.Now()) {
		r.Log.Warn("the evidence chain began at a time that is still to come, so a clock is or was wrong",
			"reason", "it began at "+wire.At(began).String())
	}
	return requests.Since(r.Holders, began), nil
}

// saveKeys keeps what has become of the orders.
func saveKeys(ctx context.Context, tx pgx.Tx, request requests.Request) error {
	for _, each := range request.Keys {
		_, err := tx.Exec(ctx, saveKey, string(request.ID), each.Purpose, each.Year, each.Class,
			string(each.Process), string(each.State), filled(each.Asked), filled(each.Certificate))
		if err != nil {
			return err
		}
	}
	return nil
}

// key returns the order.
func (r keyRow) key() requests.Key {
	return requests.Key{
		Ring: requests.Ring{Purpose: r.Purpose, Year: r.Year, Class: r.Class}, Process: r.Process,
		State: r.State, Asked: value(r.Asked), Certificate: value(r.Certificate),
	}
}
