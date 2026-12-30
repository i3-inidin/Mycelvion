// The rule that merges rows with too few people behind them.

package reports

import (
	"cmp"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
)

// row is the usage of several parts with the people behind it.
type row struct {
	Sum

	people map[string]bool
}

// add adds a part.
func (r *row) add(part Part) {
	r.Cost += part.Cost
	r.Calls += part.Calls
	r.Input += part.Input
	r.Output += part.Output
	for _, person := range part.People {
		if r.people == nil {
			r.people = map[string]bool{}
		}
		r.people[person] = true
	}
}

// merge adds up the parts by their keys; a part counts in the row of each of its keys. The rest is what
// counts in no row: parts without a key, and rows with too few people behind them. If the rest itself
// has too few, the cheapest rows join it, in the end all of them; it is then the sum of everything,
// which may always be shown. The rest is nil when there is none.
func merge(parts []Part, keys func(part Part) []string, least people.Least) (sums map[string]Sum, rest *Sum) {
	rows := map[string]*row{}
	for _, part := range parts {
		for _, key := range keys(part) {
			if rows[key] == nil {
				rows[key] = &row{}
			}
			rows[key].add(part)
		}
	}
	maps.DeleteFunc(rows, func(_ string, each *row) bool { return !least.Shows(len(each.people)) })
	left := remaining(parts, keys, rows)
	for left != nil && !least.Shows(len(left.people)) && len(rows) > 0 {
		delete(rows, cheapest(rows))
		left = remaining(parts, keys, rows)
	}
	sums = make(map[string]Sum, len(rows))
	for key, each := range rows {
		sums[key] = each.Sum
	}
	if left != nil {
		rest = &left.Sum
	}
	return sums, rest
}

// remaining returns the usage that counts in none of the rows, or nil when there is none.
func remaining(parts []Part, keys func(part Part) []string, rows map[string]*row) *row {
	var left *row
	for _, part := range parts {
		if slices.ContainsFunc(keys(part), func(key string) bool { return rows[key] != nil }) {
			continue
		}
		if left == nil {
			left = &row{}
		}
		left.add(part)
	}
	return left
}

// cheapest returns the key of the row that is missed least. Rows without people come last, because they
// hide nobody.
func cheapest(rows map[string]*row) string {
	hides := func(key string) int { return min(len(rows[key].people), 1) }
	return slices.MinFunc(slices.Collect(maps.Keys(rows)), func(a, b string) int {
		return cmp.Or(cmp.Compare(hides(b), hides(a)), cmp.Compare(rows[a].Cost, rows[b].Cost), cmp.Compare(a, b))
	})
}
