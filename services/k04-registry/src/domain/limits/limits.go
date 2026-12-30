// Package limits says what an admission allows, and how one set of limits narrows another (K04 LLD 2
// and 3). An admission only restricts (I-16), so nothing here ever makes a limit wider.
package limits

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Autonomy is how far an agent goes without a person.
type Autonomy string

// The autonomies.
const (
	Assist     Autonomy = "assist"
	Supervised Autonomy = "supervised"
	Unattended Autonomy = "unattended"
)

// autonomies are all of them, the lowest first.
var autonomies = []Autonomy{Assist, Supervised, Unattended}

// Limits is what an admission allows (Limits in the contract). A list that is nil and any other member
// that is empty is a limit that nobody has set; an empty list allows nothing.
type Limits struct {
	ActionTypes []string `json:"action_types,omitzero"`
	Tools       []string `json:"tools,omitzero"`
	Models      []string `json:"models,omitzero"`
	DataClasses []string `json:"data_classes,omitzero"`
	Autonomy    Autonomy `json:"autonomy_ceiling,omitzero"`
	MaxRuntime  Duration `json:"max_runtime,omitzero"`
	MaxSteps    int      `json:"max_steps,omitzero"`
	MaxSessions int      `json:"max_sessions,omitzero"`
	Contacts    []string `json:"contacts,omitzero"`
	RuleOfTwo   []string `json:"rule_of_two,omitzero"`
}

// Fault names a limit that somebody asked for and cannot have.
type Fault struct{ Limit string }

// Error implements error.
func (f *Fault) Error() string {
	return "limits: " + f.Limit + " does not lie within what the manifest declares and was asked for"
}

// Narrow returns these limits after somebody has asked for narrower ones. What they do not name stays as
// it is, and a limit that is not set here cannot be asked for: this kind does not have it. Only where
// the platform runs sessions, their limits and the contacts can be set by whoever asks first.
func (l Limits) Narrow(wanted Limits, sessions bool) (Limits, error) {
	made, fits := l, map[string]bool{}
	made.ActionTypes, fits["action_types"] = narrowList(l.ActionTypes, wanted.ActionTypes, false)
	made.Tools, fits["tools"] = narrowList(l.Tools, wanted.Tools, false)
	made.Models, fits["models"] = narrowList(l.Models, wanted.Models, false)
	made.DataClasses, fits["data_classes"] = narrowList(l.DataClasses, wanted.DataClasses, false)
	made.RuleOfTwo, fits["rule_of_two"] = narrowList(l.RuleOfTwo, wanted.RuleOfTwo, false)
	made.Contacts, fits["contacts"] = narrowList(l.Contacts, wanted.Contacts, sessions)
	made.Autonomy, fits["autonomy_ceiling"] = narrowAutonomy(l.Autonomy, wanted.Autonomy)
	made.MaxRuntime, fits["max_runtime"] = narrowRuntime(l.MaxRuntime, wanted.MaxRuntime, sessions)
	made.MaxSteps, fits["max_steps"] = narrowNumber(l.MaxSteps, wanted.MaxSteps, sessions)
	made.MaxSessions, fits["max_sessions"] = narrowNumber(l.MaxSessions, wanted.MaxSessions, sessions)
	for _, limit := range slices.Sorted(maps.Keys(fits)) {
		if !fits[limit] {
			return Limits{}, &Fault{limit}
		}
	}
	return made, nil
}

// narrowList returns the wanted list, and whether it can be had. Free says that a list which is not set
// can be asked for.
func narrowList(has, wanted []string, free bool) ([]string, bool) {
	switch {
	case wanted == nil:
		return has, true
	case has == nil:
		return wanted, free
	}
	return wanted, !slices.ContainsFunc(wanted, func(item string) bool { return !slices.Contains(has, item) })
}

// narrowNumber does the same with a number.
func narrowNumber(has, wanted int, free bool) (int, bool) {
	switch {
	case wanted == 0:
		return has, true
	case has == 0:
		return wanted, free
	}
	return wanted, wanted <= has
}

// narrowAutonomy does the same with an autonomy.
func narrowAutonomy(has, wanted Autonomy) (Autonomy, bool) {
	if wanted == "" {
		return has, true
	}
	return wanted, slices.Index(autonomies, wanted) <= slices.Index(autonomies, has)
}

// narrowRuntime does the same with a duration.
func narrowRuntime(has, wanted Duration, free bool) (Duration, bool) {
	if wanted == "" {
		return has, true
	}
	asked, err := wanted.Length()
	if err != nil {
		return "", false
	}
	if has == "" {
		return wanted, free
	}
	most, err := has.Length()
	return wanted, err == nil && asked <= most
}

// Duration is an ISO 8601 duration in days, hours, minutes and seconds (Duration in k07.definition.v1).
type Duration string

// duration is its form. Longer numbers do not fit into what they are compared with.
var duration = regexp.MustCompile(`^P(?:(\d{1,5})D)?(?:T(?:(\d{1,5})H)?(?:(\d{1,5})M)?(?:(\d{1,5})S)?)?$`)

// Length returns how long it is. A duration of nothing is an error.
func (d Duration) Length() (time.Duration, error) {
	parts := duration.FindStringSubmatch(string(d))
	if parts == nil {
		return 0, fmt.Errorf("%.40q is not a duration that can be compared", string(d))
	}
	var length time.Duration
	for index, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
		if parts[index+1] == "" {
			continue
		}
		count, err := strconv.Atoi(parts[index+1])
		if err != nil {
			return 0, fmt.Errorf("%.40q is not a duration: %w", string(d), err)
		}
		length += time.Duration(count) * unit
	}
	if length == 0 {
		return 0, fmt.Errorf("%.40q is a duration of nothing", string(d))
	}
	return length, nil
}
