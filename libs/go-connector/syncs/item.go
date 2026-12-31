// One item: its readers first, then its content, and what follows when that does not work.

package syncs

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// What becomes of an item in a sync.
const (
	// delivered: K09 has taken it.
	delivered = "delivered"
	// confirmed: K09 had it already as it is, or has only got its readers.
	confirmed = "confirmed"
	// deleted: K09 has deleted it, because it is gone.
	deleted = "deleted"
	// leftOut: K09 does not have it as the source has it.
	leftOut = "left_out"
)

// The limits of k09.ingest.v1 for the ID of an item and for its rights.
const (
	longestID     = 512
	mostReaders   = 5000
	longestReader = 256
)

var (
	errID       = errors.New("the ID of the item is none that K09 takes")
	errTooLarge = errors.New("the content is larger than the worker takes")
	errReaders  = errors.New("the rights have more readers than K09 takes, or one without a proper ID")
)

// one deals with one item. Its error is about more than this item, and ends the sync.
func (r *run) one(ctx context.Context, each task) error {
	outcome, err := r.bring(ctx, each)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	if outcome != leftOut {
		r.settled(each.ID)
	}
	r.Counted.Add(1, outcome)
	return nil
}

// bring gives K09 what it does not have of an item yet, and says what has become of the item.
func (r *run) bring(ctx context.Context, each task) (string, error) {
	if each.Gone {
		return r.remove(ctx, each.ID)
	}
	var readers *Readers
	if r.sharing != nil {
		var outcome string
		var err error
		if readers, outcome, err = r.readers(ctx, &each); err != nil || outcome != "" {
			return outcome, err
		}
	}
	if each.onlyRights || each.held && each.version == each.Version {
		return confirmed, nil
	}
	if r.isRefused(each) {
		return leftOut, nil
	}
	content, err := r.content(ctx, each.Item)
	switch {
	case errors.Is(err, connector.ErrGone):
		return r.remove(ctx, each.ID)
	case r.isOver(ctx, err):
		return "", err
	case errors.Is(err, errTooLarge), errors.Is(err, errID):
		return r.refuse(ctx, each, r.Problems.New("invalid.request", problem.WithCause(err))), nil
	case err != nil:
		return r.postpone(ctx, each, err), nil
	}
	return r.deliver(ctx, each, readers, content)
}

// readers reads who may read an item. K09 gets them before the content: whatever becomes of the content,
// nobody then reads by rights that are gone. An outcome says that nothing is left to do.
func (r *run) readers(ctx context.Context, each *task) (readers *Readers, outcome string, err error) {
	if each.Shared {
		if each.held, _, err = r.share(ctx, each.ID, Readers{Taken: time.Now(), Stale: true}); err != nil {
			return nil, "", err
		}
	}
	found := Readers{Taken: time.Now()}
	found.Rights, err = r.sharing.Rights(ctx, each.ID)
	if err == nil {
		err = check(found.Rights)
	}
	switch {
	case errors.Is(err, connector.ErrGone):
		outcome, err = r.remove(ctx, each.ID)
		return nil, outcome, err
	case r.isOver(ctx, err):
		return nil, "", err
	case err != nil:
		// Nobody knows who may read it, so nobody does until the worker knows it.
		if _, _, err := r.share(ctx, each.ID, Readers{Taken: found.Taken, Stale: true}); err != nil {
			return nil, "", err
		}
		each.Shared = true
		return nil, r.postpone(ctx, *each, err), nil
	}
	if each.held {
		each.held, each.version, err = r.share(ctx, each.ID, found)
		each.Shared = false
	}
	return &found, "", err
}

// check refuses rights that k09.ingest.v1 cannot carry. Without some of the readers they would be others.
func check(rights connector.Rights) error {
	everybody := slices.Concat(rights.Groups, rights.Persons)
	if rights.Owner != "" {
		everybody = append(everybody, rights.Owner)
	}
	improper := func(id string) bool {
		return id == "" || !utf8.ValidString(id) || utf8.RuneCountInString(id) > longestReader
	}
	if max(len(rights.Groups), len(rights.Persons)) > mostReaders || slices.ContainsFunc(everybody, improper) {
		return errReaders
	}
	return nil
}

// content reads what is in an item. The worker never holds more of it than K09 takes.
func (r *run) content(ctx context.Context, item connector.Item) (content []byte, err error) {
	switch {
	case !isProper(item.ID):
		return nil, errID
	case item.Size > r.Largest:
		return nil, errTooLarge
	}
	body, err := r.Adapter.Content(ctx, item)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, body.Close()) }()
	content, err = io.ReadAll(io.LimitReader(body, r.Largest+1))
	if err == nil && int64(len(content)) > r.Largest {
		err = errTooLarge
	}
	return content, err
}

// deliver gives K09 an item with its content.
func (r *run) deliver(ctx context.Context, each task, readers *Readers, content []byte) (string, error) {
	delivery := Delivery{Item: each.Item, Readers: readers, Content: content, Key: wire.NewID()}
	err := r.patiently(ctx, func(ctx context.Context) error { return r.Keeper.Deliver(ctx, r.source.ID, delivery) })
	answer, isProblem := problem.As(err)
	switch {
	case err == nil:
		return delivered, nil
	case ctx.Err() != nil:
		return "", err
	case !isProblem:
		// Not even a message can be made of it, e.g. because its title is no proper text.
		return r.refuse(ctx, each, r.Problems.New("invalid.request", problem.WithCause(err))), nil
	case is(err, "invalid.label", "invalid.data_class"):
		// Nobody knows how to protect the item now, or K09 may not keep it. That holds for what K09 has of it
		// as well.
		if _, err := r.remove(ctx, each.ID); err != nil {
			return "", err
		}
		return r.refuse(ctx, each, err), nil
	case is(err, "conflict.erased"), answer.Class == problem.Invalid && !is(err, "invalid.not_found"):
		return r.refuse(ctx, each, err), nil
	case answer.Class == problem.Internal:
		return r.postpone(ctx, each, err), nil
	}
	return "", err
}

// share gives K09 the readers of an item. It says whether K09 has the item, and in which version.
func (r *run) share(ctx context.Context, name string, readers Readers) (held bool, version string, err error) {
	if !isProper(name) {
		return false, "", nil
	}
	err = r.patiently(ctx, func(ctx context.Context) (err error) {
		version, err = r.Keeper.Share(ctx, r.source.ID, name, readers)
		return err
	})
	if is(err, "invalid.not_found") {
		return false, "", nil
	}
	return err == nil, version, err
}

// remove deletes an item in K09, if K09 has it.
func (r *run) remove(ctx context.Context, name string) (outcome string, err error) {
	if !isProper(name) {
		return confirmed, nil
	}
	err = r.patiently(ctx, func(ctx context.Context) error { return r.Keeper.Delete(ctx, r.source.ID, name) })
	switch {
	case is(err, "invalid.not_found"):
		return confirmed, nil
	case err != nil:
		return "", err
	}
	return deleted, nil
}

// isProper reports whether K09 can have an item with this ID.
func isProper(id string) bool {
	return id != "" && utf8.ValidString(id) && utf8.RuneCountInString(id) <= longestID
}

// isOver reports whether an error of the adapter is about the whole source, or the sync has ended.
func (r *run) isOver(ctx context.Context, err error) bool {
	return err != nil && (ctx.Err() != nil || errors.Is(err, connector.ErrAway))
}

// is reports whether K09 has answered for one of these reasons.
func is(err error, reasons ...string) bool {
	answer, isProblem := problem.As(err)
	return isProblem && slices.ContainsFunc(reasons, answer.HasReason)
}
