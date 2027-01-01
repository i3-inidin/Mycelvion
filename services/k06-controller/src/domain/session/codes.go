// The codes of the errors with which sessions and steps end.

package session

// The codes of errors that a session finds by itself, without the component.
const (
	// noSandbox is that of a start, or of an agent program, of which nobody has heard any more.
	noSandbox = "unavailable.sandbox"
	// noAnswer is that of a call that has not come back.
	noAnswer = "unavailable.provider"
	// stolen is that of a ticket that somebody else has used too.
	stolen = "forbidden.session"
	// halted is that of a step that a halt has cut off.
	halted = "halted.halt"
	// notAllowed is that of something that the rule of two does not let happen.
	notAllowed = "forbidden.rule_of_two"
)

// own begins the codes of K06.
const own = "k06."
