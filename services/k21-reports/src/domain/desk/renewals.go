// Admissions that end on a day (K21 LLD 2.3): the people of an entry in the registry have to renew them
// before.

package desk

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
)

// AskRenewal opens the obligation to renew an admission, some time before its last day.
const AskRenewal Duty = "renewals"

// Term says until when an entry of the registry is admitted.
type Term struct {
	Admission wire.ID
	Entry     wire.ID
	// Ends is the end of the last day.
	Ends time.Time
}

// Terms are kept in the ledger, for every entry that of the admission that lasts longest.
type Terms interface {
	// Extend keeps a term, and reports whether the entry is admitted for longer than before.
	Extend(ctx context.Context, term Term) (bool, error)
	// Forget drops the term of an admission, and reports whether there was one.
	Forget(ctx context.Context, admission wire.ID) (bool, error)
	// Term returns that of an admission, or nil.
	Term(ctx context.Context, admission wire.ID) (*Term, error)
}

// Lasts notes until when an admission lasts. Whoever had to renew the one before has done it.
func (i *Intake) Lasts(ctx context.Context, term Term) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		longer, err := ledger.Extend(ctx, term)
		if err != nil || !longer {
			return err
		}
		if err := ledger.Meet(ctx, obligations.RenewAdmission, string(term.Entry)); err != nil {
			return err
		}
		return ledger.Plan(ctx, AskRenewal, term.Admission, term.Ends.Add(-i.times.Renewal))
	})
}

// Withdrawn notes that an admission has ended before its last day, so nobody has to renew it.
func (i *Intake) Withdrawn(ctx context.Context, admission, entry wire.ID) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		found, err := ledger.Forget(ctx, admission)
		if err != nil || !found {
			return err
		}
		return ledger.Meet(ctx, obligations.RenewAdmission, string(entry))
	})
}

// askRenewal opens the obligation for those who answer for the entry on this day.
func (d *Duties) askRenewal(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	term, err := ledger.Term(ctx, work.About)
	if err != nil || term == nil {
		return Result{}, err
	}
	people, err := d.intake.directory.Keepers(ctx, term.Entry)
	if err != nil {
		return Result{Again: pause(askPauses, work), Reason: err}, nil
	}
	return Result{}, ledger.Owe(ctx, obligations.Renew(term.Entry, people, term.Ends))
}
