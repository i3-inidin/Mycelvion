// The register of data requests.

package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	insertRequest = `INSERT INTO data_request (id, kind, subject, opener, area, note, opened, due)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	// updateRequest leaves out what the outbox marks (Told). The note goes with the end of the request.
	updateRequest = `UPDATE data_request SET evidence = $2, resumed = $3, delayed = $4, ended = $5, rejected = $6,
  erased = $7, entries = $8, note = CASE WHEN $5::timestamptz IS NULL THEN note END WHERE id = $1`
	// savePart keeps what has become of a holder's part. The parts of a new request are not there yet.
	savePart = `INSERT INTO data_request_part
  (request, component, first, state, round, asked, confirmation, confirmed, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (request, component) DO UPDATE SET state = excluded.state, round = excluded.round,
  asked = excluded.asked, confirmation = excluded.confirmation, confirmed = excluded.confirmed,
  evidence = excluded.evidence`
	told = "UPDATE data_request SET told = true WHERE id = $1"

	// lockRequest lets changes of a request come one after the other. The request is read afterwards, so
	// that each change sees what the one before has left.
	lockRequest = "SELECT id FROM data_request WHERE id = $1 FOR UPDATE"

	selectRequests = `SELECT id::text, kind, subject, opener, area, note, opened, due, evidence, resumed, erased,
  told, delayed, ended, rejected, entries,
  (SELECT jsonb_agg(jsonb_build_object('component', component, 'first', first, 'state', state, 'round', round,
    'asked', asked, 'confirmation', confirmation, 'confirmed', confirmed, 'evidence', evidence,
    'repetition', repetition)
    ORDER BY component) FROM data_request_part WHERE request = data_request.id) AS parts,
  (SELECT jsonb_agg(jsonb_build_object('purpose', purpose, 'year', year, 'class', class, 'process', process,
    'state', state, 'asked', asked, 'certificate', certificate) ORDER BY purpose, year, class, process)
    FROM data_request_key WHERE request = data_request.id) AS keys,
  (SELECT jsonb_agg(jsonb_build_object('decision', decision, 'holder', holder, 'justification', justification,
    'at', at) ORDER BY number) FROM data_request_decision WHERE request = data_request.id) AS decisions
FROM data_request `
	oneRequest = selectRequests + "WHERE id = $1"
	// ofPerson and ofArea return a page and one more, which says that there is another page.
	older    = " AND ($2 = '' OR id < nullif($2, '')::uuid) ORDER BY id DESC LIMIT $3"
	ofPerson = selectRequests + "WHERE subject = $1" + older
	ofArea   = selectRequests + "WHERE area = $1" + older

	// page is how many requests a list has at a time.
	page = 100
)

// Requests is the register of data requests.
type Requests struct {
	Records
	// Holders are those that a new request asks: the registry of the holders.
	Holders []requests.Holder
	// Objects erases the objects that the controller has chosen, Keys destroys the rings of a person,
	// Proofs makes the proof packages, and Sources get what holders have about a person.
	Objects Eraser
	Keys    Destroyer
	Proofs  Maker
	Sources Sources
	// Measure reports how many requests of a kind a holder has not confirmed for too long.
	Measure func(kind requests.Kind, holder string, count int)
	// Remaining reports how much time is left for the request of each kind that is due first, less than
	// nothing after its day. A kind without a request that is owed is not there.
	Remaining func(left map[requests.Kind]time.Duration)
}

// Told marks in a transaction that the event of an opening is out.
func Told(ctx context.Context, tx pgx.Tx, id wire.ID) error {
	_, err := tx.Exec(ctx, told, string(id))
	return err
}

// Open keeps a new request and asks the first holders. A repeated call gets the request as it stands now.
func (r *Requests) Open(
	ctx context.Context, request *server.Request, wanted requests.Request,
) (requests.Request, error) {
	id, err := r.change(ctx, request, func(tx pgx.Tx) (wire.ID, error) {
		made := wanted.Open(r.Holders, r.Now())
		note, err := r.seal(ctx, made.Note, notePlace(made.ID))
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, insertRequest, string(made.ID), string(made.Kind), string(made.Subject),
			string(made.Opener), string(made.Area), note, made.Opened, made.Due)
		if store.Repeats(err, "data_request_open") {
			return "", requests.ErrOpen
		}
		if err != nil {
			return "", err
		}
		opened := requests.Step{Change: requests.WasOpened}
		if made.Evidence, err = r.prove(ctx, &made, opened); err != nil {
			return "", err
		}
		if _, err := r.ask(ctx, tx, &made); err != nil {
			return "", err
		}
		return made.ID, r.save(ctx, tx, made)
	})
	if err != nil {
		return requests.Request{}, err
	}
	return r.Find(ctx, id)
}

// ask publishes what K17 has to ask now, and says whether there was something. A new round has an entry of
// its own.
func (r *Requests) ask(ctx context.Context, tx pgx.Tx, request *requests.Request) (bool, error) {
	asked := request.Ask(r.Now())
	for _, each := range asked {
		if !each.New || each.Round == 1 {
			continue
		}
		reference, err := r.prove(ctx, request, requests.Step{Change: requests.WasResumed})
		if err != nil {
			return false, err
		}
		request.Resumed = reference
		break
	}
	for _, each := range asked {
		if err := r.Journal.Ask(ctx, tx, *request, each); err != nil {
			return false, err
		}
	}
	return len(asked) > 0, nil
}

// Confirm records what a holder has done and returns the entry about it. The same confirmation again
// returns the same entry. No sealed text is read, so holders can confirm without K18.
func (r *Requests) Confirm(
	ctx context.Context, id wire.ID, component string, said requests.Confirmation,
) (reference wire.EvidenceRef, err error) {
	err = r.Database.Write(ctx, func(tx pgx.Tx) error {
		request, err := r.lock(ctx, tx, lockRequest, id)
		if err != nil {
			return err
		}
		if request == nil {
			return requests.ErrUnknown
		}
		if request.Repeats(component, said) {
			reference, err = r.repeated(ctx, tx, request, component, said)
			return err
		}
		said.Repeated = wire.Timestamp{}
		changed, err := request.Confirm(component, said, r.Now())
		if err != nil {
			return err
		}
		part := request.Part(component)
		if changed {
			confirmed := requests.Step{Change: requests.WasConfirmed, Holder: component, Result: said.Result}
			if part.Evidence, err = r.prove(ctx, request, confirmed); err != nil {
				return err
			}
			err = r.save(ctx, tx, *request)
		}
		reference = part.Evidence
		return err
	})
	return reference, err
}

// lock returns a request that nobody else can change until the transaction ends, without its texts. It is
// nil if the statement has found none.
func (r *Requests) lock(ctx context.Context, tx pgx.Tx, statement string, id wire.ID) (*requests.Request, error) {
	locked, err := tx.Exec(ctx, statement, string(id))
	if err != nil || locked.RowsAffected() == 0 {
		return nil, err
	}
	stored, err := readRequests(ctx, tx, oneRequest, string(id))
	if err != nil {
		return nil, err
	}
	found := stored[0].request(r.Holders)
	return &found, nil
}

// save keeps what has become of a request and its parts.
func (r *Requests) save(ctx context.Context, tx pgx.Tx, request requests.Request) error {
	_, err := tx.Exec(ctx, updateRequest, string(request.ID), filled(request.Evidence), filled(request.Resumed),
		filled(request.Delayed), filled(request.Ended), request.Refused, filled(request.Erased), request.Entries)
	if err != nil {
		return err
	}
	for _, each := range request.Parts {
		var said *requests.Confirmation
		if !each.Confirmed.IsZero() {
			said = &each.Said
		}
		_, err := tx.Exec(ctx, savePart, string(request.ID), each.Component, each.First, string(each.State),
			each.Round, filled(each.Asked), said, filled(each.Confirmed), filled(each.Evidence))
		if err != nil {
			return err
		}
	}
	return saveKeys(ctx, tx, request)
}

// Find returns a request with its texts, or requests.ErrUnknown.
func (r *Requests) Find(ctx context.Context, id wire.ID) (requests.Request, error) {
	found, err := r.list(ctx, oneRequest, string(id))
	if err != nil {
		return requests.Request{}, err
	}
	if len(found) == 0 {
		return requests.Request{}, requests.ErrUnknown
	}
	return found[0], nil
}

// OfPerson returns the requests about a person, the newest first, from the one after the given ID on. The
// last value is where the next page starts; it is empty if there is none.
func (r *Requests) OfPerson(
	ctx context.Context, person wire.Pseudonym, after wire.ID,
) ([]requests.Request, wire.ID, error) {
	return cut(r.list(ctx, ofPerson, string(person), string(after), page+1))
}

// OfArea returns the requests that were opened in an area, like OfPerson.
func (r *Requests) OfArea(
	ctx context.Context, area wire.Area, after wire.ID,
) ([]requests.Request, wire.ID, error) {
	return cut(r.list(ctx, ofArea, string(area), string(after), page+1))
}

// cut returns a page of what a statement has found, and where the next one starts.
func cut(found []requests.Request, err error) ([]requests.Request, wire.ID, error) {
	if err != nil || len(found) <= page {
		return found, "", err
	}
	return found[:page], found[page-1].ID, nil
}

// list returns requests with their texts.
func (r *Requests) list(ctx context.Context, statement string, arguments ...any) ([]requests.Request, error) {
	var stored []requestRow
	err := r.Database.Read(ctx, func(tx pgx.Tx) (err error) {
		stored, err = readRequests(ctx, tx, statement, arguments...)
		return err
	})
	if err != nil {
		return nil, err
	}
	found := make([]requests.Request, len(stored))
	for index, each := range stored {
		if found[index], err = r.read(ctx, each); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// read returns a request with its texts, and its keys as they are now.
func (r *Requests) read(ctx context.Context, stored requestRow) (found requests.Request, err error) {
	found = stored.request(r.Holders)
	for index := range found.Keys {
		found.Keys[index].State = found.Keys[index].StateAt(r.Now())
	}
	if found.Note, err = r.open(ctx, stored.Note, notePlace(found.ID)); err != nil {
		return requests.Request{}, err
	}
	for index, each := range stored.Decisions {
		place := decisionPlace(found.ID, index+1)
		if found.Decisions[index].Justification, err = r.open(ctx, each.Justification, place); err != nil {
			return requests.Request{}, err
		}
	}
	return found, nil
}

// notePlace is where the sealed note of a request belongs.
func notePlace(request wire.ID) string { return fmt.Sprintf("data-request/%s/note", request) }
