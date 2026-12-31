// The closed list of what may leave a unit (contract k15.telemetry.v1): names of attributes, and the
// form of their values. The collector has the same list and drops everything else (K15 LLD 2).

package telemetry

import (
	_ "embed"
	"encoding/json/v2"
	"regexp"
	"slices"
)

//go:embed generated/k15.telemetry.v1.json
var listText []byte

// Name is the name of an attribute.
type Name string

// The names of the contract for measurements and steps. A Run stands only in steps.
const (
	Operation     Name = "operation"
	Caller        Name = "caller"
	Provider      Name = "provider"
	Code          Name = "code"
	Alert         Name = "alert"
	Origin        Name = "origin"
	Run           Name = "run"
	Kind          Name = "kind"
	Outcome       Name = "outcome"
	Subject       Name = "subject"
	Purpose       Name = "purpose"
	Area          Name = "area"
	Agent         Name = "agent"
	Tool          Name = "tool"
	ActionType    Name = "action_type"
	Model         Name = "model"
	TaskType      Name = "task_type"
	QuestionClass Name = "question_class"
	DataClass     Name = "data_class"
	TestSet       Name = "test_set"
)

// description says what a measurement is. In the contract, those of single components have the number of
// the component before their names.
type description struct {
	Name       string `json:"name"`
	Form       form   `json:"form"`
	Unit       string `json:"unit"`
	Attributes []Name `json:"attributes"`
}

// rules are the names of the contract with the places where they are allowed, the forms of values, and
// the measurements that K15 relies on.
type rules struct {
	Sender []struct {
		Name string `json:"name"`
	} `json:"sender"`
	Names []struct {
		Name  Name   `json:"name"`
		Place string `json:"place"`
	} `json:"names"`
	Values struct {
		Form   string `json:"form"`
		Person string `json:"person"`
	} `json:"values"`
	Measurements []description `json:"measurements"`
	Own          []description `json:"own"`
}

var (
	declared = readRules(listText)
	// list holds every name of the contract with the place where it may stand.
	list = declared.list()
	// valueForm is the form of the values of measurements and steps: names and references, no text.
	valueForm = regexp.MustCompile(declared.Values.Form)
	// person matches what stands for a person in a text: a pseudonym, or an e-mail address.
	person = regexp.MustCompile(declared.Values.Person)
)

// readRules reads the generated contract. CI makes sure that it is whole.
func readRules(text []byte) rules {
	var document struct {
		Content rules `json:"content"`
	}
	if err := json.Unmarshal(text, &document); err != nil {
		panic("telemetry: the contract with the names cannot be read: " + err.Error())
	}
	return document.Content
}

// list returns all names with their places.
func (r rules) list() map[Name]string {
	names := map[Name]string{}
	for _, each := range r.Names {
		names[each.Name] = each.Place
	}
	return names
}

// inLogs reports whether a log line may use a name.
func inLogs(name string) bool {
	_, known := list[Name(name)]
	return known
}

// inMeasurements reports whether measurements may use all names.
func inMeasurements(names []Name) bool {
	return !slices.ContainsFunc(names, func(name Name) bool { return list[name] != "all" })
}

// agreed reports whether a measurement of a component is what the contract says about its name. A name that
// is not in the contract is the unit's own affair; no alert and no dashboard knows it.
func (r rules) agreed(component string, made description) bool {
	single := component + "." + made.Name
	for _, each := range slices.Concat(r.Measurements, r.Own) {
		if each.Name == made.Name || each.Name == single {
			return each.Form == made.Form && each.Unit == made.Unit && slices.Equal(each.Attributes, made.Attributes)
		}
	}
	return true
}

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
