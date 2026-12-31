// What is true for every installation of this version of the product.

package facts

// Topic is what a statement is about.
type Topic string

// The topics of the statements.
const (
	Purpose   Topic = "purpose"
	Oversight Topic = "oversight"
	Limits    Topic = "limits"
)

// Statement is true for every installation. Its ID stays when only the words change, so that K01 can show
// it in another language.
type Statement struct {
	ID    string `json:"id"`
	Topic Topic  `json:"topic"`
	Text  string `json:"text"`
}

// statements follow from the invariants (HLD 6) and from the hard limits, which no switch changes
// (ADR-0028). Whoever changes one of those changes the statement with it.
var statements = []Statement{
	{"platform", Purpose, "The platform answers questions from the organisation's own knowledge and lets " +
		"agents carry out tasks for people. This installation belongs to one organisation alone."},
	{"delegation", Oversight, "An agent has no rights of its own. It acts for a person who has given it a " +
		"task, or for a service account that a person answers for, and never with more rights than they have."},
	{"decision", Oversight, "People decide. No decision that has legal or similarly significant effects on a " +
		"person is left to a machine."},
	{"approval", Oversight, "Rules can make an action wait until a person has approved it. No agent can " +
		"approve anything."},
	{"halt", Oversight, "People with the right to do so can stop an agent, a model or the whole installation " +
		"at any time."},
	{"evidence", Oversight, "Every action has an entry in an evidence chain, in which a later change would " +
		"show."},
	{"ai-notice", Limits, "The answers are made by an AI, and each of them says so."},
	{"sources", Limits, "The assistant uses only sources that the person who asks may read, and names them."},
	{"abstention", Limits, "If the sources do not carry an answer, the assistant says that it has none."},
	{"errors", Limits, "An answer can still be wrong. Check it before you rely on it for something important."},
	{"people", Limits, "The platform does not rank, score or assess people, and does not infer their emotions " +
		"or moods."},
}
