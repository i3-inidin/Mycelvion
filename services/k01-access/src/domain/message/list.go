// What a person finds when they look for their messages.

package message

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Reader is a person who looks for their messages.
type Reader struct {
	Person wire.Pseudonym
	// Area is where they work now, and Areas are all of theirs.
	Area  wire.Area
	Areas []wire.Area
}

// Page is the part of their messages that a person wants, in a language that they read.
type Page struct {
	Language string
	// Before is the last message that they have got already, or nothing.
	Before wire.ID
	Limit  int
}

// Shown is a message as its person gets it (Message of k01.api.v1).
type Shown struct {
	Notice

	ID       wire.ID        `json:"id"`
	Kind     Kind           `json:"kind"`
	Area     wire.Area      `json:"area,omitzero"`
	Time     wire.Timestamp `json:"time"`
	Seen     bool           `json:"seen"`
	Workflow string         `json:"workflow,omitzero"`
	About    wire.ID        `json:"about,omitzero"`
	Subject  string         `json:"subject,omitzero"`
	Text     string         `json:"text,omitzero"`
	Language string         `json:"language,omitzero"`
	Link     string         `json:"link,omitzero"`
	Title    string         `json:"title,omitzero"`
}

// Say adds what the message says, in one of its languages.
func (s *Shown) Say(content Content, language string) {
	words := content.Texts[language]
	s.Subject, s.Text, s.Language = words.Subject, words.Text, language
	s.Link, s.Title = content.Link, content.Title
}

// List is what a person finds, the newest first (MessageList of k01.api.v1).
type List struct {
	Count

	Messages []Shown `json:"messages"`
}

// Count says how much a person has not seen, and nothing about what it is.
type Count struct {
	// Unseen counts all messages of this area and of none that the person has not seen yet.
	Unseen int `json:"unseen"`
	// Elsewhere has the other areas of the person in which some wait.
	Elsewhere []Waiting `json:"elsewhere,omitempty"`
}

// Waiting says how many messages of an area the person has not seen.
type Waiting struct {
	Area   wire.Area `json:"area"`
	Unseen int       `json:"unseen"`
}
