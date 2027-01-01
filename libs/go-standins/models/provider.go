// Package models plays a provider of models with the interfaces of OpenAI, Anthropic and AWS Bedrock. The
// same question always gets the same answer, so that a test can say what has to come out, and the provider
// can also do what providers do wrong. Who serves the handler decides where, and with which certificate.
package models

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Models that do not just answer. A model with the name status-<number> refuses every call with that
// status and repeats the question in its message. Every other name is that of a model that answers: it
// repeats the last message, or makes the smallest document that fits the schema of the call.
const (
	// CallsTool proposes a call of the first tool, with the smallest arguments the tool takes.
	CallsTool = "calls-tool"
	// Hesitates never accepts a call.
	Hesitates = "hesitates"
	// Silent says nothing more after its first word.
	Silent = "silent"
	// BreaksOff loses the connection after its first word.
	BreaksOff = "breaks-off"
)

// retryAfter is when a model that refuses says that it can be asked again.
const retryAfter = 7 * time.Second

// Question is a call as the provider got it.
type Question struct {
	Path   string
	Header http.Header
	Body   string
}

// Skill writes the document that a call wants in the form of a schema. It gets the text of every message and
// says whether it knows how to answer.
type Skill func(messages []string, schema map[string]any) (document string, knows bool)

// Provider is the handler. Left gets the name of a model that waits when its caller has gone.
type Provider struct {
	Left chan string

	mu        sync.Mutex
	accepts   string
	skills    map[string]Skill
	questions []Question
}

// New returns a provider that takes one credential, or without one every call.
func New(accepts string) *Provider {
	return &Provider{Left: make(chan string, 16), accepts: accepts, skills: map[string]Skill{}}
}

// Teach gives a model a skill. What the skill does not know, and what other models are asked, still gets the
// smallest document.
func (p *Provider) Teach(model string, skill Skill) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.skills[model] = skill
}

// Accept replaces the credential.
func (p *Provider) Accept(accepts string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.accepts = accepts
}

// Questions returns all calls so far.
func (p *Provider) Questions() []Question {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.questions)
}

// call is what decides about the answer, whatever the interface.
type call struct {
	model    string
	messages []string
	// tool is the name of the first tool, and parameters what it takes.
	tool       string
	parameters map[string]any
	schema     map[string]any
	inputs     []string
	query      string
	documents  []string
}

// voice says an answer in the words of an interface.
type voice interface {
	// mediaType is that of an answer.
	mediaType() string
	// refuse answers with an error instead. Its message repeats what was asked, as those of real
	// providers do.
	refuse(status int, repeated string)
	// begin opens the answer when the model has read so many words.
	begin(read int)
	say(word string)
	propose(name, arguments string)
	// end says how it ends, and how many words the model has read and written.
	end(proposed bool, read, written int)
}

// ServeHTTP implements http.Handler.
func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	p.mu.Lock()
	accepts := p.accepts
	p.questions = append(p.questions, Question{r.URL.Path, r.Header.Clone(), string(body)})
	p.mu.Unlock()
	out := &stream{w, http.NewResponseController(w)}
	read, shown, voice := readChat, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), voice(chat{out})
	switch path.Base(r.URL.Path) {
	case "messages":
		read, shown, voice = readMessages, r.Header.Get("X-Api-Key"), &blocks{stream: out}
	case "converse-stream":
		read, voice = readConverse(r.URL), &frames{stream: out}
	}
	refuse := func(status int, repeated string) {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter/time.Second)))
		w.Header().Set("Location", "https://elsewhere.example.org/")
		voice.refuse(status, repeated)
	}
	asked, err := read(body)
	if err != nil {
		refuse(http.StatusBadRequest, string(body))
		return
	}
	if accepts != "" && shown != accepts {
		refuse(http.StatusUnauthorized, asked.text())
		return
	}
	if name, isStatus := strings.CutPrefix(asked.model, "status-"); isStatus {
		status, _ := strconv.Atoi(name)
		refuse(status, asked.text())
		return
	}
	switch path.Base(r.URL.Path) {
	case "embeddings":
		write(w, http.StatusOK, asked.vectors())
	case "rerank":
		write(w, http.StatusOK, asked.scores())
	case "completions", "messages", "converse-stream":
		p.speak(w, r, asked, voice)
	default:
		refuse(http.StatusNotFound, r.URL.Path)
	}
}

// write sends a JSON document. A caller that has gone gets nothing.
func write(w http.ResponseWriter, status int, document any) {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(text)
}

// text returns the last message.
func (c call) text() string {
	if len(c.messages) == 0 {
		return ""
	}
	return c.messages[len(c.messages)-1]
}

// words counts the words of all messages, which are the tokens of this provider.
func (c call) words() int { return len(strings.Fields(strings.Join(c.messages, " "))) }

// speak streams an answer.
func (p *Provider) speak(w http.ResponseWriter, r *http.Request, asked call, voice voice) {
	if asked.model == Hesitates {
		p.wait(r, asked.model)
		return
	}
	w.Header().Set("Content-Type", voice.mediaType())
	w.WriteHeader(http.StatusOK)
	voice.begin(asked.words())
	answer := "You said: " + asked.text()
	if asked.schema != nil {
		answer = p.document(asked)
	}
	proposes := asked.model == CallsTool && asked.tool != ""
	if proposes {
		answer = ""
		voice.propose(asked.tool, documentFor(asked.parameters))
	}
	for word := range strings.SplitAfterSeq(answer, " ") {
		if word == "" {
			// Nothing is said beside a proposal.
			continue
		}
		voice.say(word)
		switch asked.model {
		case Silent:
			p.wait(r, asked.model)
			return
		case BreaksOff:
			panic(http.ErrAbortHandler)
		}
	}
	voice.end(proposes, asked.words(), len(strings.Fields(answer)))
}

// document returns the document that a call wants.
func (p *Provider) document(asked call) string {
	p.mu.Lock()
	skill := p.skills[asked.model]
	p.mu.Unlock()
	if skill != nil {
		if document, knows := skill(asked.messages, asked.schema); knows {
			return document
		}
	}
	return documentFor(asked.schema)
}

// wait lasts until the caller has gone.
func (p *Provider) wait(r *http.Request, model string) {
	<-r.Context().Done()
	p.Left <- model
}

// stream writes the events of an answer, or an error instead, in the form that most interfaces have.
type stream struct {
	w          http.ResponseWriter
	controller *http.ResponseController
}

func (s *stream) mediaType() string { return "text/event-stream" }

func (s *stream) refuse(status int, repeated string) {
	write(s.w, status, map[string]any{"error": map[string]any{
		"type": "refused_for_test", "param": "messages[0].content", "code": nil, "message": "Not possible: " + repeated,
	}})
}

// send writes a document as one event at once. When the caller has gone, the next wait or the end of the
// answer notices it.
func (s *stream) send(document any) {
	text, err := json.Marshal(document, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	s.write("data: " + string(text))
}

// write sends the lines of one event.
func (s *stream) write(lines string) { s.raw([]byte(lines + "\n\n")) }

// raw sends bytes at once.
func (s *stream) raw(event []byte) {
	_, _ = s.w.Write(event)
	_ = s.controller.Flush()
}
