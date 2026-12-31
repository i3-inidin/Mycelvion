// Package conversations has what a conversation is and whom it belongs to (K05 LLD 3).
package conversations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

const (
	// Recent is how many turns before a question matter for understanding it (K05 LLD 6).
	Recent = 6
	// titleLength is how many characters a title has at most.
	titleLength = 80
)

var (
	// ErrUnknown says that the person has no such open conversation in the area.
	ErrUnknown = errors.New("no such conversation")
	// ErrFull says that a conversation takes no more questions.
	ErrFull = errors.New("the conversation is full")
)

// Owner is the person and the area that a conversation belongs to. Nobody else finds it.
type Owner struct {
	Person wire.Pseudonym
	Area   wire.Area
}

// written are the channels in which people write themselves. Behind the others there can be a program that writes
// for its person.
var written = []string{"web", "teams", "slack"}

// Conversation is a conversation without its turns.
type Conversation struct {
	ID    wire.ID
	Owner Owner
	// Title is the beginning of the first question; empty until there is one.
	Title    string
	Channel  string
	Language string
	// Classes are the data classes that its questions and answers have had so far.
	Classes []string
	// Questions is how many were asked, including the one that is being answered.
	Questions int
	Created   time.Time
	// Active is when the last question came in.
	Active time.Time
	// Closed is when it ended for the person; zero while it is open.
	Closed time.Time
}

// Personal reports whether what comes in this conversation are the words of the person, as far as the channel
// shows it.
func (c Conversation) Personal() bool { return slices.Contains(written, c.Channel) }

// Turn is a question with its answer.
type Turn struct {
	// Run is the run in which the answer was given.
	Run wire.ID
	// Class is the highest data class of the question, its conversation and the evidence.
	Class string
	// Preferences are the entries of the personal memory (K12) that the answer has followed.
	Preferences []wire.ID
	Answer      answers.Answer
}

// Export is a conversation for a person who wants to know everything about them; without an ID there is none.
type Export struct {
	Conversation Conversation
	Turns        []Turn
	// More says that there are later ones.
	More bool
}

// Notice is what other components get to know of an answer besides its outcome: classes and numbers, never a
// text.
type Notice struct {
	Task, QuestionClass string
	// Dropped is how many claims of the draft do not count.
	Dropped int
	Latency time.Duration
}

// Dialogue is a conversation while a question in it is being answered.
type Dialogue interface {
	// Conversation returns the conversation with this question already counted.
	Conversation() Conversation
	// Earlier returns the last turns before the question, at most Recent, the oldest of them first.
	Earlier() []Turn
	// Keep adds the answer to the conversation and announces it to other components, both or neither. The
	// error is ErrUnknown when the conversation has ended in the meantime.
	Keep(ctx context.Context, turn Turn, notice Notice) error
}

// Title returns the beginning of a question on one line and without half a word at the end.
func Title(question string) string {
	line := strings.Join(strings.Fields(question), " ")
	if utf8.RuneCountInString(line) <= titleLength {
		return line
	}
	cut := string([]rune(line)[:titleLength-1])
	if space := strings.LastIndexByte(cut, ' '); space > 0 {
		cut = cut[:space]
	}
	return cut + "…"
}
