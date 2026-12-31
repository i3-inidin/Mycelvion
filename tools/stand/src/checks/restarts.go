// Which programs have ended by themselves during the outages and were started again.

package checks

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// restarts keeps the account of all containers that were started again. A program whose description asks for
// that may end, but everybody has to see it.
type restarts struct {
	table strings.Builder
	last  map[string]int
}

// begin takes over how often containers were started again before the first outage.
func (r *restarts) begin(counted map[string]int) {
	r.last = map[string]int{}
	r.after(outage{name: "everything before the first outage", hangs: true}, counted)
}

// after writes down who was started again since the last look. Docker counts from the beginning when a
// container gets its power back.
func (r *restarts) after(each outage, counted map[string]int) {
	for _, container := range slices.Sorted(maps.Keys(counted)) {
		times := counted[container]
		if each.hangs || !each.takes([]string{container}) {
			times -= r.last[container]
		}
		if times > 0 {
			fmt.Fprintf(&r.table, "| %s | %s | %d |\n", each.name, container, times)
		}
	}
	r.last = counted
}

// text returns the account as a table, or says that there is nothing in it.
func (r *restarts) text() string {
	if r.table.Len() == 0 {
		return "No program has ended by itself.\n"
	}
	return "| During or after | Ended by itself | Started again |\n|---|---|---|\n" + r.table.String()
}
