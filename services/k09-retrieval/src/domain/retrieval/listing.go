// The list of statements (2.2): the newest first, or those that have some words. Nothing in it tells that
// there are others which the person may not read.

package retrieval

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// portion is how many statements are read and decided at once, however few of them somebody wants.
const portion = 200

// Listing says which statements a person wants to see.
type Listing struct {
	// Space and Status narrow the list, unless they are empty.
	Space  string
	Status knowledge.Status
	// About are the words to look for. Without them the newest statements come first.
	About string
	// After is the last statement that the person has seen, or empty.
	After wire.ID
	// Limit is how many statements a page has at most.
	Limit int
}

// listing is the work on one page.
type listing struct {
	*Service
	reader Reader
	wanted Listing
	// before is the last statement that was looked at, and ended says that there are no more.
	before wire.ID
	ended  bool
	// rest are the statements that the person may read and that are not on the page yet.
	rest []release
	// by has the decision about each of them. K03 decides every portion on its own.
	by map[wire.ID]*decided
}

// List returns a page of the statements that the person may read, as Statement and Show would return each
// of them. The page is full as long as there are enough of them, and every answer takes until the next full
// half second. So its length does not tell that something was left out, and its time only when K09 had to go
// through very many.
func (s *Service) List(ctx context.Context, reader Reader, wanted Listing) ([]Statement, error) {
	came := time.Now()
	work := &listing{Service: s, reader: reader, wanted: wanted, before: wanted.After, by: map[wire.ID]*decided{}}
	page, err := work.page(ctx)
	if stopped := wait(ctx, came); stopped != nil {
		return nil, stopped
	}
	return page, err
}

// page returns the next page. An empty one would end the paging, so it goes on when everything that was
// meant for the page has ended meanwhile.
func (l *listing) page(ctx context.Context) ([]Statement, error) {
	for {
		for len(l.rest) < l.wanted.Limit && !l.ended {
			if err := l.more(ctx); err != nil {
				return nil, err
			}
		}
		next := l.rest[:min(len(l.rest), l.wanted.Limit)]
		l.rest = l.rest[len(next):]
		shown, err := l.show(ctx, next)
		if err != nil || len(shown) > 0 || len(next) == 0 {
			return shown, err
		}
	}
}

// more adds those of the next statements that the person may read.
func (l *listing) more(ctx context.Context) error {
	next := l.newest
	if l.wanted.About != "" {
		next = l.matching
	}
	found, err := next(ctx)
	if err != nil {
		return err
	}
	decided, err := decide(ctx, l.Rights, found)
	if err != nil {
		return err
	}
	for _, each := range found {
		if decided.allows(each) {
			l.rest = append(l.rest, release{hit: &hit{said: each}})
			l.by[each.ID] = decided
		}
	}
	if l.wanted.About != "" && l.wanted.After != "" {
		return l.resume()
	}
	return nil
}

// newest returns the next statements by their age. Where they begin says the ID alone, so nobody learns
// whether there is such a statement.
func (l *listing) newest(ctx context.Context) (found []*said, err error) {
	err = l.Records.Read(ctx, func(ctx context.Context) error {
		reached, err := l.reach(ctx)
		if err != nil {
			return err
		}
		ids, err := l.Records.NewestStatements(ctx, knowledge.Selection{
			Area: l.reader.Area, Spaces: reached.told(), Status: l.wanted.Status, Before: l.before, Limit: portion,
		})
		if err != nil {
			return err
		}
		if l.ended = len(ids) < portion; !l.ended {
			l.before = ids[len(ids)-1]
		}
		found, err = l.inOrder(ctx, reached, ids)
		return err
	})
	return found, err
}

// matching returns the statements in force that the full-text index finds, the best first. Without this
// index there is no list: a shorter one would look like all there is.
func (l *listing) matching(ctx context.Context) (found []*said, err error) {
	l.ended = true
	reached, err := l.reach(ctx)
	if err != nil || reached.in.Generation == 0 || len(reached.rooms) == 0 {
		return nil, err
	}
	entries, err := l.Index.Search(ctx, reached.in, knowledge.Question{
		Words: l.wanted.About, Sources: []wire.ID{}, Spaces: reached.told(), Limit: candidates,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]wire.ID, len(entries))
	for index, each := range entries {
		ids[index] = each.Passage.ID
	}
	err = l.Records.Read(ctx, func(ctx context.Context) error {
		if reached, err = l.reach(ctx); err != nil {
			return err
		}
		found, err = l.inOrder(ctx, reached, ids)
		return err
	})
	return found, err
}

// reach returns what the reader can reach in the space that they have named, if any.
func (l *listing) reach(ctx context.Context) (*stock, error) {
	if l.wanted.Space == "" {
		return l.stock(ctx, l.reader, nil)
	}
	return l.stock(ctx, l.reader, []string{l.wanted.Space})
}

// inOrder returns those of the statements that belong on the list, in the order of their IDs here.
func (l *listing) inOrder(ctx context.Context, reached *stock, ids []wire.ID) (found []*said, err error) {
	known, err := l.statements(ctx, reached, ids)
	for _, id := range ids {
		if each := known[id]; each != nil && l.belongs(&each.Statement) {
			found = append(found, each)
		}
	}
	return found, err
}

// belongs reports whether a statement is one of those that the person wants to see.
func (l *listing) belongs(statement *knowledge.Statement) bool {
	return !statement.Erased() && (l.wanted.About == "" || statement.Status.InForce()) &&
		(l.wanted.Status == "" || l.wanted.Status == statement.Status)
}

// resume leaves out everything up to the last statement that the person has seen. If it is not among those
// that they may read now, it makes no difference why.
func (l *listing) resume() error {
	at := slices.IndexFunc(l.rest, func(each release) bool { return each.said.ID == l.wanted.After })
	if at < 0 {
		return l.Problems.New("invalid.request",
			problem.WithDetail("after: the search does not find this statement now; begin again without it"))
	}
	l.rest = l.rest[at+1:]
	return nil
}

// show returns what is left of a page at the last look, with an entry in the evidence chain for each
// statement (I-03).
func (l *listing) show(ctx context.Context, page []release) (shown []Statement, err error) {
	if err := l.relate(ctx, l.reader, page); err != nil {
		return nil, err
	}
	ids := make([]wire.ID, len(page))
	for index, each := range page {
		ids[index] = each.said.ID
	}
	now, err := l.left(ctx, nil, ids)
	if err != nil {
		return nil, err
	}
	var entries []evidence.Entry
	for _, each := range page {
		statement, there := now.statements[each.said.ID]
		if !there || !l.belongs(&statement) {
			continue
		}
		made, err := l.tell(ctx, each.said, statement)
		if err != nil {
			return nil, err
		}
		made.Relations = each.relations
		shown = append(shown, *made)
		by := proof{decided: l.by[statement.ID], words: l.wanted.About, now: time.Now()}
		entries = append(entries, by.entry(each.ref(), each.said))
	}
	if len(shown) == 0 {
		return nil, nil
	}
	_, err = l.Chain.WriteAll(ctx, entries)
	if err != nil {
		return nil, err
	}
	return shown, nil
}
