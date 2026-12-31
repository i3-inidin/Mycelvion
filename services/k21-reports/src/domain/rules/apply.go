// What the rules in force say about a signal.

package rules

import (
	"slices"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// InForce is the version of a rule that counts or watches now.
type InForce struct {
	Setting
	Version int            `json:"version"`
	Since   wire.Timestamp `json:"since"`
	// Matched is the number of incidents to which the version applied, or would have.
	Matched int `json:"matched"`
}

// Name returns the rule with its version, as incidents and the evidence chain name it.
func (r InForce) Name() string { return r.Rule.ID + "@" + strconv.Itoa(r.Version) }

// Reaction is a consequence that a rule asks for.
type Reaction struct {
	Consequence Consequence
	// Scope says what a halt stops.
	Scope signals.Part
	// Rule is the first rule that asks for it, with its version.
	Rule string
}

// Outcome is what the rules say after a signal.
type Outcome struct {
	Severity  Severity
	Reactions []Reaction
	// Applied names the rules that counted, Watching those that would have.
	Applied, Watching []string
}

// Apply returns what rules say about a signal. The rules are those for its kind. Earlier are the times
// of the signals of its group before it, the newest first, as many and as old as Reach says. A signal
// that no rule covers has the severity low and no consequences.
func Apply(inForce []InForce, at time.Time, earlier []time.Time) Outcome {
	outcome := Outcome{Severity: Low}
	for _, each := range inForce {
		if !each.Rule.Pattern.holds(at, earlier) {
			continue
		}
		if each.State != Active {
			outcome.Watching = append(outcome.Watching, each.Name())
			continue
		}
		outcome.Applied = append(outcome.Applied, each.Name())
		if each.Rule.Severity.Above(outcome.Severity) {
			outcome.Severity = each.Rule.Severity
		}
		for _, consequence := range each.Rule.Consequences {
			outcome.add(Reaction{Consequence: consequence, Rule: each.Name()}, each.Rule.HaltScope)
		}
	}
	return outcome
}

// add adds a reaction that no rule before has asked for.
func (o *Outcome) add(reaction Reaction, scope signals.Part) {
	if reaction.Consequence == Halt {
		reaction.Scope = scope
	}
	if !slices.ContainsFunc(o.Reactions, func(each Reaction) bool {
		return each.Consequence == reaction.Consequence && each.Scope == reaction.Scope
	}) {
		o.Reactions = append(o.Reactions, reaction)
	}
}

// holds reports whether enough signals have come within the time of the pattern.
func (p Pattern) holds(at time.Time, earlier []time.Time) bool {
	missing := p.Threshold - 1 // without the signal itself
	return missing == 0 || len(earlier) >= missing && !earlier[missing-1].Before(at.Add(-p.window()))
}

// window returns the time in which the signals have to come.
func (p Pattern) window() time.Duration { return time.Duration(p.WindowHours) * time.Hour }

// Reach returns how many signals before the current one the rules have to know, and from how long ago.
func Reach(inForce []InForce) (count int, window time.Duration) {
	for _, each := range inForce {
		if missing := each.Rule.Pattern.Threshold - 1; missing > 0 {
			count, window = max(count, missing), max(window, each.Rule.Pattern.window())
		}
	}
	return count, window
}
