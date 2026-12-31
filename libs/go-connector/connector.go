// Package connector says what the adapter of a standard has to do for a connector worker, which keeps K09 in
// step with one source (K09 LLD part 2, 2). Everything that is the same for all standards is in the package
// syncs.
package connector

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	// ErrUnknownToken says that the source does not know a token any more. The worker then goes through the
	// whole source.
	ErrUnknownToken = errors.New("the source does not know the token any more")
	// ErrGone says that an item is not there any more, or that the worker may no longer read it.
	ErrGone = errors.New("the item is gone")
	// ErrAway says that the source does not answer, or that it refuses the worker altogether. It ends the
	// sync. Every other error about an item means only this item.
	ErrAway = errors.New("the source does not answer")
)

// Adapter reads a source. Its errors reach the log, so they name no item and no content.
type Adapter interface {
	// Changes visits the items that are new, changed or gone since a token, and returns the token for the
	// next time. Without a token it visits every item there is. It ends with the first error of a visit.
	//
	// An adapter that cannot see its source returns ErrAway: when nothing is visited, the source is empty,
	// and K09 deletes what it has of it. An adapter whose source does not say which items were shared with
	// others returns no token, so that every sync goes through the whole source. While a long visit of
	// everything runs, the worker may ask for the changes since a token.
	Changes(ctx context.Context, since string, visit func(Change) error) (until string, err error)
	// Content opens what is in an item.
	Content(ctx context.Context, item Item) (io.ReadCloser, error)
}

// Sharing is an adapter whose source says who may read an item. Without it only an administrator can say
// that, with a mapping.
type Sharing interface {
	Adapter
	// Rights returns who may read the item with this ID now.
	Rights(ctx context.Context, id string) (Rights, error)
}

// Item is what a source says about an item besides its content and its readers. The limits of the lengths
// are those of ItemMetadata in k09.ingest.v1.
type Item struct {
	// ID stays the same as long as the item exists.
	ID string
	// Version changes with everything that K09 keeps of the item: content, title, link, container and label.
	Version string
	// Container is the part of the source that has the item, such as a site or a directory. An administrator
	// maps readers to it.
	Container string
	MediaType string
	Title     string
	Link      string
	Modified  time.Time
	// Label is the sensitivity label.
	Label string
	// Language has two letters, or is empty when the source does not say it.
	Language string
	// ExternalAuthor says whether somebody outside the organisation has written it. It is nil when the source
	// does not say it.
	ExternalAuthor *bool
	// Size is how many bytes the content has, or 0 when the source does not say it.
	Size int64
}

// Change is an item as a sync finds it.
type Change struct {
	Item
	// Gone says that the item is not there any more, or that the worker may no longer read it. Then only the
	// ID is set.
	Gone bool
	// Shared says that others than before may read the item.
	Shared bool
}

// Rights are the readers of an item, by their IDs at the IDM of the source.
type Rights struct {
	Groups  []string
	Persons []string
	Owner   string
	// OrganisationWide says that the source opens the item to everybody in the organisation.
	OrganisationWide bool
}

// waitingKey is the key of the function that Wait tells.
type waitingKey struct{}

// WithWaiting returns a context in which Wait tells a function that it begins (true) and ends (false).
func WithWaiting(ctx context.Context, told func(waits bool)) context.Context {
	return context.WithValue(ctx, waitingKey{}, told)
}

// Wait is for an adapter whose source asks for fewer requests, e.g. with the status 429. It waits as long as
// the source says, and meanwhile the worker says that it is throttled.
func Wait(ctx context.Context, pause time.Duration) error {
	if told, wanted := ctx.Value(waitingKey{}).(func(bool)); wanted {
		told(true)
		defer told(false)
	}
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(pause):
		return nil
	}
}
