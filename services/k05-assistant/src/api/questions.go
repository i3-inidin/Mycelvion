// Questions and their answers, as one JSON document or as a stream of verified claims (K05 LLD 2).

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/line"
)

// endTime is how long the end of a question may take, its entry in the evidence chain and its turn in the
// conversation. It does not count as time of the answer, because every question gets its end.
const endTime = 10 * time.Second

// Dialogues are the conversations in which a question can be asked.
type Dialogues interface {
	Begin(ctx context.Context, owner conversations.Owner, channel, language string) (conversations.Dialogue, error)
	Continue(ctx context.Context, owner conversations.Owner, id wire.ID) (conversations.Dialogue, error)
}

// Desk takes questions.
type Desk struct {
	Dialogues Dialogues
	Assistant *asking.Assistant
	Line      *line.Line
	// Gate is closed during a halt; it ends the answers that are in work.
	Gate server.Gate
	// Time is how long one answer may take.
	Time time.Duration
	// Stopping ends when the unit is told to stop. Answers in work then end too, as streams do anyway, so
	// that no question is left without its end.
	Stopping context.Context
}

// Questions returns the handlers of the operations with which somebody asks.
func Questions(desk Desk) server.Handlers {
	return server.Handlers{"ask": desk.ask, "askNew": desk.askNew}
}

// job is a question that has its place.
type job struct {
	work  *asking.Work
	leave func()
	call  callctx.Call
	// until is when the time for the answer is over.
	until time.Time
}

// opening opens the conversation of a question for its owner.
type opening func(owner conversations.Owner) (conversations.Dialogue, error)

// take gives a question its place, its conversation, and its entry in the evidence chain. After an error
// there is nothing left to do.
func (d *Desk) take(
	ctx context.Context, request *server.Request, question asking.Question, open opening,
) (*job, error) {
	owner, err := askerOf(request)
	if err != nil {
		return nil, err
	}
	waiting, end := d.untilStop(ctx)
	leave, err := d.Line.Enter(waiting)
	end()
	if err != nil {
		return nil, refusal(err)
	}
	made := &job{leave: leave, call: request.Call, until: time.Now().Add(d.Time)}
	dialogue, err := open(owner)
	if err == nil {
		question.Run, question.Direct = request.Call.Run, request.Call.Token.Actor == nil
		made.work, err = d.Assistant.Begin(ctx, dialogue, question)
	}
	if err != nil {
		leave()
		return nil, refusal(err)
	}
	return made, nil
}

// untilStop returns a context that also ends when the unit is told to stop.
func (d *Desk) untilStop(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, end := context.WithCancel(ctx)
	release := context.AfterFunc(d.Stopping, end)
	return ctx, func() {
		release()
		end()
	}
}

// answer makes the answer within its time. Its end is proven even when that time is over, or when nobody
// waits any more.
func (j *job) answer(ctx context.Context, listener asking.Listener) (*answers.Answer, error) {
	defer j.leave()
	call := j.call
	if call.Deadline.IsZero() || j.until.Before(call.Deadline) {
		call.Deadline = j.until
	}
	limited, end := callctx.With(ctx, call)
	j.work.Make(limited, listener)
	end()
	call.Deadline = time.Now().Add(endTime)
	ctx, end = callctx.With(context.WithoutCancel(ctx), call)
	defer end()
	answer, err := j.work.Finish(ctx)
	return answer, refusal(err)
}

// ask answers the operation of the same name.
func (d *Desk) ask(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wish struct {
		Question string   `json:"question"`
		Stream   bool     `json:"stream"`
		Spaces   []string `json:"spaces"`
	}
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	question := asking.Question{Text: wish.Question, Spaces: wish.Spaces}
	taken, err := d.take(ctx, request, question, func(owner conversations.Owner) (conversations.Dialogue, error) {
		return d.Dialogues.Continue(ctx, owner, wire.ID(request.Path["conversation"]))
	})
	if err != nil {
		return nil, err
	}
	if wish.Stream {
		return server.Stream(taken.stream), nil
	}
	answer, err := d.wait(ctx, taken)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, answer), nil
}

// askNew answers the operation of the same name.
func (d *Desk) askNew(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wish struct {
		Question string   `json:"question"`
		Channel  string   `json:"channel"`
		Language string   `json:"language"`
		Spaces   []string `json:"spaces"`
	}
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	question := asking.Question{Text: wish.Question, Spaces: wish.Spaces}
	taken, err := d.take(ctx, request, question, func(owner conversations.Owner) (conversations.Dialogue, error) {
		return d.Dialogues.Begin(ctx, owner, wish.Channel, wish.Language)
	})
	if err != nil {
		return nil, err
	}
	answer, err := d.wait(ctx, taken)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, answer).
		WithHeader("Location", "/v1/conversations/"+string(taken.work.Conversation())), nil
}

// wait returns the whole answer. A halt ends the work, as it ends a stream.
func (d *Desk) wait(ctx context.Context, taken *job) (*answers.Answer, error) {
	ctx, end := d.untilStop(ctx)
	defer end()
	ctx, done := server.WhileOpen(ctx, d.Gate, taken.call)
	defer done()
	return taken.answer(ctx, nobody{})
}

// nobody listens while an answer is made that goes out in one piece.
type nobody struct{}

func (nobody) Step(asking.Step) error    { return nil }
func (nobody) Claim(answers.Claim) error { return nil }

// askerOf returns who asks. An agent asks with a step of its task plan, which has to be checked and used up
// first (K05 LLD 5); that is not built yet, so an agent gets no answer in the name of its person.
func askerOf(request *server.Request) (conversations.Owner, error) {
	token := request.Call.Token
	if _, agent := token.Agent(); agent || token.Step != nil || !token.Subject.IsPerson() {
		return conversations.Owner{}, Catalogue.New("unavailable.not_built",
			problem.WithCause(errors.New("agents cannot ask yet")))
	}
	return conversations.Owner{Person: token.Subject, Area: token.Area}, nil
}
