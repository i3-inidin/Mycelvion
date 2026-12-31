// Handing over what a holder has about the person of an access request (K17 LLD 3).

package postgres

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// Sources get what holders have; exports.Exports does.
type Sources interface {
	// Fetch returns a page of what a holder has about the person of a request.
	Fetch(ctx context.Context, request wire.ID, holder, after string) (requests.Page, error)
}

// Export returns a page of what a holder has about the person, for somebody who may see the request. The
// evidence chain has it before anybody gets the page, and nothing of it stays here.
func (r *Requests) Export(
	ctx context.Context, request requests.Request, by wire.Pseudonym, holder, after string,
) (requests.Page, error) {
	if err := request.CheckExport(by, holder, r.Now()); err != nil {
		return requests.Page{}, err
	}
	page, err := r.Sources.Fetch(ctx, request.ID, holder, after)
	if err != nil {
		return requests.Page{}, err
	}
	if err := r.Journal.HandedOver(ctx, request.ID, holder); err != nil {
		return requests.Page{}, err
	}
	return page, nil
}
