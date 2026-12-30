// The forms in which K21 can keep and prove what a signal names.

package signals

import (
	"regexp"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The forms of contract k21.incidents.v1. An action type is as long as the evidence chain takes it.
var (
	agentForm  = regexp.MustCompile(`^a-[0-9a-z]{26}$`)
	nameForm   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)
	actionForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)
	codeForm   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$`)
)

const (
	// maxCodes is the number of codes that a signal keeps.
	maxCodes = 50
	// unreadable begins the code that says which part a source named in a form that nobody can use.
	unreadable = "unreadable."
)

// Readable returns the signal without what no contract can carry. A code says for each part that it is
// missing, so that nobody takes the signal for one that never named it. The signal itself counts: that
// something happened is more important than a name in a wrong form.
func (s Signal) Readable() Signal {
	var missing []string
	keep := func(value, part string, form *regexp.Regexp) string {
		if value == "" || form.MatchString(value) {
			return value
		}
		missing = append(missing, unreadable+part)
		return ""
	}
	s.Agent = wire.Pseudonym(keep(string(s.Agent), string(Agent), agentForm))
	s.Tool = keep(s.Tool, string(Tool), nameForm)
	s.ActionType = keep(s.ActionType, string(ActionType), actionForm)
	s.Reference = keep(s.Reference, "reference", nameForm)
	var codes []string
	for _, code := range s.Codes {
		if readable := keep(code, "code", codeForm); readable != "" {
			codes = append(codes, readable)
		}
	}
	codes = append(missing, codes...)
	s.Codes = codes[:min(len(codes), maxCodes)]
	return s
}
