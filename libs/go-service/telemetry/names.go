// The closed list of what may leave a unit: names of attributes, and the form of their values. The
// collector has the same list and drops everything else (K15 LLD 2).

package telemetry

import (
	"regexp"
	"slices"
)

// Name is the name of an attribute. Only the names in this file leave a unit (K15 LLD 2).
type Name string

// The names for measurements, steps and log lines.
const (
	Operation  Name = "operation"
	Caller     Name = "caller"
	Provider   Name = "provider"
	Code       Name = "code"
	Origin     Name = "origin"
	Run        Name = "run"
	Kind       Name = "kind"
	Outcome    Name = "outcome"
	Subject    Name = "subject"
	Purpose    Name = "purpose"
	Area       Name = "area"
	Agent      Name = "agent"
	Tool       Name = "tool"
	ActionType Name = "action_type"
	Model      Name = "model"
	TaskType   Name = "task_type"
	DataClass  Name = "data_class"
)

// logNames holds every name a log line may use: the ones above and those that only help to find a
// fault. A new name is added here, with the question whether it can ever hold content.
var logNames = func() map[string]bool {
	allowed := map[string]bool{}
	for _, name := range []Name{
		Operation, Caller, Provider, Code, Origin, Run, Kind, Outcome, Subject, Purpose, Area, Agent, Tool,
		ActionType, Model, TaskType, DataClass,
	} {
		allowed[string(name)] = true
	}
	for _, name := range []string{
		// Who and where.
		leftOut, "component", "version", "profile", "address", "node", "term", "cluster", "contract",
		// What happened, in the words of the code.
		"error", "reason", "rule", "stack", "waits_for", "trace", "status", "ms", "id",
		// How much.
		"size", "entries", "indexed", "halts", "count", "attempt", "policy_version",
		// How something was signed.
		"algorithm",
	} {
		allowed[name] = true
	}
	return allowed
}()

var (
	// valueForm is the form of the values of measurements and steps: names and references, no text.
	valueForm = regexp.MustCompile(`^[A-Za-z0-9._:/+-]{0,128}(@[0-9]+)?$`)
	// person matches what stands for a person in a text: a pseudonym, or an e-mail address.
	person = regexp.MustCompile(`\b[px]-[0-9a-z]{26}\b|[\p{L}0-9._%+-]+@[\p{L}0-9-]+(\.[\p{L}0-9-]+)+`)
)

// isValue reports whether a text can be the value of a measurement or a step.
func isValue(value string) bool {
	return valueForm.MatchString(value) && !person.MatchString(value)
}

// cover hides people in a text of the unit's own code, such as the cause of an error.
func cover(text string) string {
	return person.ReplaceAllString(text, "[person]")
}

// permitted returns the values, or false when one of them has not the form of a value.
func permitted(values []string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !isValue(value) })
}
