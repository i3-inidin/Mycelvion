// The connections of an installation in words.

package installation

import (
	"fmt"
	"slices"
	"strings"
)

// Edges describes all connections in the order of the units: who calls and follows whom, who sends to whom
// according to a configuration, as far as Configure has read it, who comes in from outside, and which
// contracts nobody provides yet.
func (i *Installation) Edges() string {
	var text strings.Builder
	for _, unit := range i.Units {
		switch program := unit.Program; {
		case program == nil:
			fmt.Fprintf(&text, "%s (%s) provides %s\n", unit.Name, unit.Workload, strings.Join(unit.Provides, ", "))
		case program.Everyone:
			fmt.Fprintf(&text, "%s (%s) is the program %s for every unit\n", unit.Name, unit.Workload, program.Image)
		default:
			fmt.Fprintf(&text, "%s (%s) is the program %s\n", unit.Name, unit.Workload, program.Image)
		}
		for _, name := range unit.Calls {
			fmt.Fprintf(&text, "  calls %s at %s\n", name, strings.Join(i.Providers(name), ", "))
		}
		if unit.Publishes != "" {
			fmt.Fprintf(&text, "  publishes %s\n", unit.Publishes)
		}
		for _, each := range slices.Concat(unit.Follows, unit.Watches) {
			fmt.Fprintf(&text, "  follows %s\n", each.Subject)
		}
		for _, program := range unit.Programs {
			fmt.Fprintf(&text, "  uses %s\n", program)
		}
		if unit.Program != nil && len(unit.Program.Consumers) > 0 {
			fmt.Fprintf(&text, "  may be used by %s\n", strings.Join(unit.Program.Consumers, ", "))
		}
		if unit.Senders != nil {
			fmt.Fprintf(&text, "  takes requests at %s\n", unit.Senders)
		}
		if unit.Outside != "" {
			fmt.Fprintf(&text, "  reaches outside: %s\n", unit.Outside)
		}
		if unit.Door != "" {
			fmt.Fprintf(&text, "  lets in from outside: %s\n", unit.Door)
		}
	}
	fmt.Fprintf(&text, "called, but not provided yet: %s\n", strings.Join(i.Missing(), ", "))
	return text.String()
}

// Missing returns the contracts that a unit calls and no unit provides yet.
func (i *Installation) Missing() []string {
	var missing []string
	for _, unit := range i.Units {
		for _, name := range unit.Calls {
			if len(i.providers[name]) == 0 {
				missing = append(missing, name)
			}
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}
