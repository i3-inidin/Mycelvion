// Messages: the texts of a template with the values of a run in their places.

package definition

import (
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// The greatest lengths of a message, in characters (contract k01.internal.v1).
const (
	longestSubject = 200
	longestText    = 4000
)

// Message returns what a step tells people, in every language of its template. K01 knows the language of
// each of them.
func (d *Definition) Message(step *Step, run expressions.Values) (Template, error) {
	given := make(map[string]string, len(step.Values))
	for _, name := range names(step.Values) {
		text, err := step.Values[name].Text(run)
		if err != nil {
			return nil, unusable(step.place + "/values/" + name)
		}
		given[name] = text
	}
	filled := Template{}
	for language, message := range d.Templates[step.Template] {
		ready := Message{Subject: fill(message.Subject, given), Text: fill(message.Text, given)}
		if utf8.RuneCountInString(ready.Subject) > longestSubject || utf8.RuneCountInString(ready.Text) > longestText {
			return nil, refusal.New(refusal.InvalidExpression,
				step.place+"/values: with them the message in "+language+" is too long")
		}
		filled[language] = ready
	}
	return filled, nil
}

// fill puts values into their places. A brace in a value is only a brace.
func fill(text string, given map[string]string) string {
	return gap.ReplaceAllStringFunc(text, func(place string) string { return given[place[1:len(place)-1]] })
}

// unusable says that an expression gives nothing that its step can use. The error of the language can have a
// value of the run in it, so only the place is named.
func unusable(place string) error {
	return refusal.New(refusal.InvalidExpression, place+": gives no value that the step can use")
}
