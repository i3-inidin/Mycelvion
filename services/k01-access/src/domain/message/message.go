// Package message has what the platform tells people (K01 LLD 5.1). Whoever has something to say hands it
// over once, and every person finds it when they look. The package reads and writes nothing itself.
package message

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ahead is how far away the end of a message can be. The minute is for a sender whose clock is ahead.
const ahead = 90*24*time.Hour + time.Minute

// The reasons for which K01 does not take a message, or has no answer about one.
var (
	// ErrUntil means that the message has ended, or that its end is too far away.
	ErrUntil = errors.New("until is not a time within the next 90 days")
	// ErrLanguage means that somebody who reads none of the languages would get no text.
	ErrLanguage = errors.New("there is no text in the language for everybody else")
	// ErrOther means that the sender has given the ID to another message.
	ErrOther = errors.New("another message has this ID")
	// ErrUnknown means that there is no such message, or none that the caller can ask for.
	ErrUnknown = errors.New("there is no such message")
)

// Kind says what a message tells (MessageKind of k01.api.v1).
type Kind string

const (
	// Text is a text of a workflow. A task can belong to it.
	Text Kind = "message"
	// Task is that a task of a workflow waits.
	Task Kind = "task"
	// Incident is that there is an incident about something for which the person answers.
	Incident Kind = "incident"
	// DataRequest is that a request of the person about their own data has ended.
	DataRequest Kind = "data_request"
)

// Worded reports whether a message brings words of its sender. For all others the application has them.
func (k Kind) Worded() bool {
	return k == Text || k == Task
}

// Wording is a text in one language.
type Wording struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// Content is what a message says. It is sealed wherever K01 keeps it.
type Content struct {
	Texts map[string]Wording `json:"texts,omitempty"`
	// Language is for everybody whose own is not among the texts.
	Language string `json:"language,omitzero"`
	Link     string `json:"link,omitzero"`
	Title    string `json:"title,omitzero"`
}

// For returns the language in which somebody gets the text who reads the given one: this very one, the same
// without a region or with another one, or the one that the sender has chosen for everybody else.
func (c Content) For(reader string) string {
	language, _, _ := strings.Cut(reader, "-")
	there := slices.Sorted(maps.Keys(c.Texts))
	for _, fits := range []func(each string) bool{
		func(each string) bool { return each == reader },
		func(each string) bool { return each == language },
		func(each string) bool { return strings.HasPrefix(each, language+"-") },
	} {
		if found := slices.IndexFunc(there, fits); found >= 0 {
			return there[found]
		}
	}
	return c.Language
}

// Message is something that people are to be told (MessageNew of k01.internal.v1).
type Message struct {
	Content
	Notice

	ID   wire.ID `json:"id"`
	Kind Kind    `json:"kind"`
	// Sender is the component that hands it over, and Fingerprint a hash of all that it has said.
	Sender      string    `json:"-"`
	Fingerprint wire.Hash `json:"-"`
	// Area is where the message belongs, and where people find it.
	Area wire.Area `json:"area"`
	// Workflow and Run are from where it comes.
	Workflow string  `json:"workflow"`
	Run      wire.ID `json:"run"`
	// About is the task that belongs to it, the incident or the data request.
	About      wire.ID          `json:"task"`
	Recipients []wire.Pseudonym `json:"recipients"`
	// Rate is how many people can have it in a minute; without one everybody has it at once.
	Rate int `json:"rate_per_minute"`
	// Until is when it ends: nobody gets it afterwards.
	Until wire.Timestamp `json:"until"`
	// Untold means that somebody who has to know it could not be found.
	Untold bool `json:"-"`
}

// Check returns why K01 does not take the message, or nil.
func (m *Message) Check(now time.Time) error {
	if !m.Until.After(now) || m.Until.After(now.Add(ahead)) {
		return ErrUntil
	}
	if _, there := m.Texts[m.Language]; m.Kind == Text && !there {
		return ErrLanguage
	}
	return nil
}

// Times returns from when on each recipient can have the message that begins at a time. With a rate they
// follow each other, and the second value is when the next message of the run can begin.
func (m *Message) Times(start time.Time) (each []time.Time, next *time.Time) {
	var apart time.Duration
	if m.Rate > 0 {
		apart = time.Minute / time.Duration(m.Rate)
	}
	for range m.Recipients {
		each = append(each, start)
		start = start.Add(apart)
	}
	if m.Rate > 0 {
		next = &start
	}
	return each, next
}

// State says for how many people a message is where, and never for whom (MessageState of k01.internal.v1).
type State struct {
	ID            wire.ID `json:"id"`
	Queued        int     `json:"queued"`
	Delivered     int     `json:"delivered"`
	Undeliverable int     `json:"undeliverable"`
	Expired       int     `json:"expired"`
	Withdrawn     int     `json:"withdrawn"`
}

// Recipients returns for how many people the message is.
func (s State) Recipients() int {
	return s.Queued + s.Delivered + s.Undeliverable + s.Expired + s.Withdrawn
}
