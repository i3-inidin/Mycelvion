// The fact sheet as a text for people.

package facts

import (
	"fmt"
	"strings"
)

// heading is the title of a chapter with the statements about a topic.
type heading struct {
	topic Topic
	title string
}

// headings are in the order of the text.
var headings = []heading{
	{Purpose, "What the system is for"},
	{Oversight, "How people keep control"},
	{Limits, "What the assistant cannot do"},
}

// locations says where a provider works.
var locations = map[string]string{
	"eu":       "in the European Union",
	"eea":      "in the European Economic Area",
	"adequate": "in a country whose data protection the European Commission has found adequate",
	"other":    "in another country",
	"local":    "part of this installation",
}

// lines collects the lines of a text.
type lines []string

// add adds a line.
func (l *lines) add(format string, values ...any) { *l = append(*l, fmt.Sprintf(format, values...)) }

// chapter starts a chapter.
func (l *lines) chapter(title string) { l.add("\n## %s\n", title) }

// Markdown returns the sheet as a text in English.
func (p Published) Markdown() []byte {
	var text lines
	text.add("# What this installation is set up to do\n")
	text.add("This fact sheet is made from the configuration. It has read this way since %s and was last "+
		"compared with the configuration at %s. Its hash is `%s`.", p.Changed, p.Checked, p.Hash)
	for _, heading := range headings {
		text.chapter(heading.title)
		for _, each := range p.Statements {
			if each.Topic == heading.topic {
				text.add("- %s", each.Text)
			}
		}
	}
	p.purposes(&text)
	p.models(&text)
	text.chapter("Where data about people is kept")
	for _, each := range p.Holders {
		text.add("- **%s**: %s. Erasure: %s.", each.Component, each.Holds, each.Erasure)
	}
	text.chapter("Whom to ask")
	if p.Contact == "" {
		text.add("The operator of this installation has not named anybody yet.")
	} else {
		text.add("%s", p.Contact)
	}
	return []byte(strings.Join(text, "\n") + "\n")
}

// purposes says what data is used for.
func (s Sheet) purposes(text *lines) {
	text.chapter("What data is used for")
	text.add("The data classes, from the lowest to the highest:\n")
	for _, each := range s.DataClasses {
		text.add("- **%s**: %s", each.ID, each.Description)
	}
	text.add("\nThe purposes:\n")
	for _, each := range s.Purposes {
		who := "Not for agents"
		if each.AgentsAllowed {
			who = "For people and agents"
		}
		text.add("- **%s**: %s. %s. Data: %s. Legal basis: %s. %s", each.Purpose, each.Description, who,
			strings.Join(each.DataClasses, ", "), each.LegalBasis, kept("The data is kept", each.RetentionDays))
	}
}

// models says which providers can receive data, and on which terms.
func (s Sheet) models(text *lines) {
	text.chapter("Models and their providers")
	if len(s.Providers) == 0 {
		text.add("No provider of models is set up.")
		return
	}
	text.add("The data classes are the most a model may receive. The admission of a model and the rules of an " +
		"area can allow less.\n")
	for _, each := range s.Providers {
		text.add("- **%s** (%s), %s. %s %s", each.ID, each.Family, locations[each.Location],
			training(each.NoTraining), kept("The provider keeps the data", each.RetentionDays))
		for _, model := range each.Models {
			state := ""
			if model.State == "measuring" {
				state = " Its quality has not been measured yet."
			}
			text.add("  - %s: %s. Data: %s.%s", model.ID, strings.Join(model.Capabilities, ", "),
				strings.Join(model.DataClasses, ", "), state)
		}
	}
}

// training says whether the provider trains with the data.
func training(excluded *bool) string {
	switch {
	case excluded == nil:
		return "Whether the provider trains with the data is not stated."
	case *excluded:
		return "The contract excludes training with the data."
	default:
		return "The contract does not exclude training with the data."
	}
}

// kept says how long data is kept.
func kept(who string, days *int) string {
	if days == nil {
		return who + " for a time that is not stated."
	}
	return fmt.Sprintf("%s for %d days.", who, *days)
}
