// The form in which data requests are stored.

package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// requestRow is a request as it is stored, in the order of selectRequests. The note is sealed.
type requestRow struct {
	ID        wire.ID
	Kind      requests.Kind
	Subject   wire.Pseudonym
	Opener    wire.Pseudonym
	Area      wire.Area
	Note      *keys.Sealed
	Opened    time.Time
	Due       time.Time
	Evidence  *wire.EvidenceRef
	Resumed   *wire.EvidenceRef
	Erased    *wire.EvidenceRef
	Told      bool
	Delayed   *time.Time
	Ended     *time.Time
	Rejected  bool
	Entries   []wire.EvidenceRef
	Parts     []partRow
	Keys      []keyRow
	Decisions []decisionRow
}

// partRow is the part of a holder as it is stored.
type partRow struct {
	Component string                 `json:"component"`
	First     bool                   `json:"first"`
	State     requests.PartState     `json:"state"`
	Round     int                    `json:"round"`
	Asked     *time.Time             `json:"asked"`
	Said      *requests.Confirmation `json:"confirmation"`
	Confirmed *time.Time             `json:"confirmed"`
	Evidence  *wire.EvidenceRef      `json:"evidence"`
	Repeated  *time.Time             `json:"repeated"`
	// Repetition is the entry about it.
	Repetition *wire.EvidenceRef `json:"repetition"`
}

// decisionRow is a decision of the controller as it is stored.
type decisionRow struct {
	Decision      requests.Verdict `json:"decision"`
	Holder        string           `json:"holder"`
	Justification *keys.Sealed     `json:"justification"`
	At            time.Time        `json:"at"`
}

// readRequests returns the rows of a statement that begins with selectRequests.
func readRequests(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]requestRow, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[requestRow])
}

// request returns the request without its texts. Whether a holder can hand data over is what the registry
// says now, so that a holder can confirm as soon as it names an export.
func (r requestRow) request(holders []requests.Holder) requests.Request {
	found := requests.Request{
		ID: r.ID, Kind: r.Kind, Subject: r.Subject, Opener: r.Opener, Area: r.Area, Opened: r.Opened, Due: r.Due,
		Evidence: value(r.Evidence), Resumed: value(r.Resumed), Told: r.Told, Delayed: value(r.Delayed),
		Ended: value(r.Ended), Refused: r.Rejected, Erased: value(r.Erased), Entries: r.Entries,
		Parts: make([]requests.Part, len(r.Parts)), Keys: make([]requests.Key, len(r.Keys)),
		Decisions: make([]requests.Decision, len(r.Decisions)),
	}
	for index, each := range r.Parts {
		found.Parts[index] = requests.Part{
			Component: each.Component, First: each.First, State: each.State, Round: each.Round,
			Asked: value(each.Asked), Said: value(each.Said), Confirmed: value(each.Confirmed),
			Evidence: value(each.Evidence), Repeated: value(each.Repeated), Repetition: value(each.Repetition),
			Exports: slices.ContainsFunc(holders, func(holder requests.Holder) bool {
				return holder.Component == each.Component && holder.Exports
			}),
		}
	}
	for index, each := range r.Keys {
		found.Keys[index] = each.key()
	}
	for index, each := range r.Decisions {
		found.Decisions[index] = requests.Decision{Verdict: each.Decision, Holder: each.Holder, At: each.At}
	}
	return found
}
