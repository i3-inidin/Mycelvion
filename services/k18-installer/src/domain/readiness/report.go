// What a check has found out, put together.

package readiness

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Item is an item of the installation guide with everything that was found out about it.
type Item struct {
	ID    ID
	Title string
	// Steps are those of the installation guide that belong to the item; a prerequisite has none.
	Steps []int
	// ToDo is what somebody has to do so that the item passes. It is empty when it has passed.
	ToDo     string
	Findings []Finding
}

// Result is that of the worst finding.
func (i Item) Result() Result {
	results := make([]Result, len(i.Findings))
	for index, finding := range i.Findings {
		results[index] = finding.Result
	}
	return worst(results)
}

// Report is what one check has found out about an installation.
type Report struct {
	Installation string
	Run          wire.ID
	// Program is the version of the program that has looked.
	Program            string
	Started, Completed time.Time
	Items              []Item
}

// Result is that of the worst item.
func (r Report) Result() Result {
	results := make([]Result, len(r.Items))
	for index, item := range r.Items {
		results[index] = item.Result()
	}
	return worst(results)
}

// With returns the items that have a result.
func (r Report) With(result Result) []ID {
	var chosen []ID
	for _, item := range r.Items {
		if item.Result() == result {
			chosen = append(chosen, item.ID)
		}
	}
	return chosen
}

// ByItem is what was found out about some of the items.
type ByItem map[ID][]Finding

// Look looks at a part of an installation.
type Look func(ctx context.Context) ByItem

// Check takes all looks at the same time. It returns every item of the installation guide, also those about
// which nothing was found out.
func Check(ctx context.Context, looks ...Look) []Item {
	all := make([]ByItem, len(looks))
	var underWay sync.WaitGroup
	for index, look := range looks {
		underWay.Go(func() { all[index] = look(ctx) })
	}
	underWay.Wait()
	items := make([]Item, len(guide))
	for index, each := range guide {
		item := Item{ID: each.id, Title: each.title, Steps: each.steps}
		for _, one := range all {
			item.Findings = append(item.Findings, one[each.id]...)
		}
		if len(item.Findings) == 0 {
			item.Findings = []Finding{Unseen("", each.unseen, nil)}
		}
		if item.Result() != Pass {
			item.ToDo = each.toDo
		}
		items[index] = item
	}
	return items
}

// Known returns a look that says what is known already.
func Known(findings ByItem) Look {
	return func(context.Context) ByItem { return findings }
}

// Confirmed returns what people have confirmed: where the record is, by item.
func Confirmed(records map[ID]string) ByItem {
	findings := ByItem{}
	for id, record := range records {
		finding := Right("", record)
		finding.SeenBy = Person
		findings[id] = []Finding{finding}
	}
	return findings
}
