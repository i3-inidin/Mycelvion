// Handing over what the holders have about a person who asks for access (K17 LLD 3). K17 keeps nothing of
// it, so there are only rules about who gets it and until when.

package requests

import (
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// fetchable is how long the data of an access request can be fetched after its completion.
const fetchable = 7 * 24 * time.Hour

var (
	// ErrNotTheirs is returned to somebody who may see a request but not the data of the person.
	ErrNotTheirs = errors.New("the data is for the person concerned and for whoever has opened the request")
	// ErrOver is returned when the time to fetch the data is over.
	ErrOver = errors.New("the time to fetch the data is over")
	// ErrPlace is returned when a holder cannot read where a page shall start.
	ErrPlace = errors.New("no page before has named this place")
)

// Page is a part of what a holder has about a person, as the holder gave it.
type Page struct {
	// Content is a JSON object. The contract of the holder says what is in it.
	Content []byte
	// Next is where the following page starts; empty in the last one.
	Next string
}

// ExportUntil returns until when there is data to fetch, or zero if there is none.
func (r *Request) ExportUntil() time.Time {
	if r.Kind != Access || r.State() != Complete || !slices.ContainsFunc(r.Parts, exported) {
		return time.Time{}
	}
	return r.Ended.Add(fetchable)
}

// CheckExport returns an error unless somebody gets the data that a holder has about the person now.
func (r *Request) CheckExport(by wire.Pseudonym, holder string, now time.Time) error {
	switch part := r.Part(holder); {
	case by != r.Subject && by != r.Opener:
		return ErrNotTheirs
	case r.Kind != Access:
		return ErrUnknown
	case r.State() != Complete:
		return ErrState
	case part == nil || !exported(*part):
		return ErrUnknown
	case !now.Before(r.Ended.Add(fetchable)):
		return ErrOver
	}
	return nil
}

// exported says whether a holder has said that it hands over data of the person.
func exported(part Part) bool { return part.Said.Export != "" }
