// How the agent program of a test begins, talks to its person and hands in its result.

package cases

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// usual is the data class of something in a case that does not say one.
const usual = "internal"

// Kept keeps the sessions with their steps and what was said in them; postgres.Sessions does.
type Kept interface {
	Sessions
	Said(ctx context.Context, id wire.ID, wanted ...wire.ID) (map[wire.ID]string, error)
	Steps(ctx context.Context, id wire.ID, revision int64) ([]session.Step, error)
}

// Answers writes into the evidence chain that an agent has answered, before anybody can read it;
// journal.Journal does.
type Answers interface {
	Answered(ctx context.Context, test *session.Session, answer wire.Hash) error
}

// Brief is what the agent program of a test has to know.
type Brief struct {
	Test  *session.Session
	Order Order
	// Memory has the entries that the agent may have. Complete is false when there are others.
	Memory   []Memory
	Complete bool
}

// Open binds a test to the key that its sandbox has made, and returns the brief. The same key may repeat it.
func (c *Calls) Open(ctx context.Context, id wire.ID, ticket string, key session.Key) (Brief, error) {
	_, order, err := c.find(ctx, id)
	if err != nil {
		return Brief{}, err
	}
	classes, err := c.Classes()
	if err != nil {
		return Brief{}, err
	}
	about, err := content{}.text()
	if err != nil {
		return Brief{}, err
	}
	brief := Brief{Order: order}
	brief.Test, err = c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		now := c.Now()
		if err := changed.Open(ticket, key, now); err != nil {
			return err
		}
		touched, err := brief.recall(changed, classes)
		if err != nil {
			return err
		}
		begins := changed.State == session.Starting
		if err = changed.Work(now); err != nil || !begins || len(order.Memory) == 0 {
			return err
		}
		changed.Recall(touched, about.ID, now)
		return nil
	}, about)
	if err != nil {
		return Brief{}, err
	}
	return brief, nil
}

// recall sets the memory that the agent may have, and returns what the session has touched with it.
func (b *Brief) recall(test *session.Session, classes marks.Classes) (marks.State, error) {
	reach, err := test.Reach(classes, highest(classes, test.Classes))
	if err != nil {
		return marks.State{}, err
	}
	contents := make([]marks.Content, len(b.Order.Memory))
	for place, each := range b.Order.Memory {
		contents[place] = marks.Content{Class: cmp.Or(each.DataClass, usual)}
	}
	kept, touched := reach.Sift(test.Touched(), contents)
	b.Memory, b.Complete = make([]Memory, len(kept)), len(kept) == len(contents)
	for index, place := range kept {
		b.Memory[index] = b.Order.Memory[place]
	}
	return touched, nil
}

// highest returns the data class that needs the most protection; empty when none of them is known.
func highest(classes marks.Classes, names []string) string {
	top := ""
	for _, name := range names {
		if marks.AtLeast(classes, name, top) {
			top = name
		}
	}
	return top
}

// Ask answers a question of the agent with the next reply of the case, which comes with the news. Without one
// the test ends: nobody knows what the person would have said.
func (c *Calls) Ask(ctx context.Context, id wire.ID, question string) error {
	test, order, err := c.find(ctx, id)
	if err != nil {
		return err
	}
	about, err := content{Question: question}.text()
	if err != nil {
		return err
	}
	texts := []session.Text{about}
	hasReply := test.Replies < len(order.Replies)
	if hasReply {
		texts = append(texts, session.NewText(order.Replies[test.Replies]))
	}
	alone := order.Input.Kind == byTrigger
	_, err = c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		now := c.Now()
		switch {
		case changed.Replies != test.Replies:
			return session.ErrBusy
		case alone:
			return changed.Alone(about.ID, nobody, now)
		case hasReply:
			return changed.Reply(about.ID, texts[1].ID, now)
		}
		return changed.Silence(about.ID, now)
	}, texts...)
	switch {
	case err != nil:
		return err
	case alone:
		return session.ErrNobody
	case !hasReply:
		return fmt.Errorf("%w: the case has no reply to this question", session.ErrEnded)
	}
	return nil
}

// Ending is what the agent program hands in at the end.
type Ending struct {
	// Limited says that something was used up. Every other end is the one of the agent, whether it could do its
	// task or not.
	Limited bool
	Answer  string
	// Abstains says that the agent cannot answer or act, and why if there is an answer.
	Abstains bool
	// Citations are the passages on which the answer rests, by the IDs of Found.
	Citations []wire.ID
}

// handed is an ending as it is kept.
type handed struct {
	Answer    string   `json:"answer"`
	Abstains  bool     `json:"abstains"`
	Citations []string `json:"citations"`
}

// Finish ends a test with what the agent hands in. The hash of an answer is in the evidence chain before
// anybody can read it, as in every session (I-03).
func (c *Calls) Finish(ctx context.Context, id wire.ID, ending Ending) error {
	test, order, err := c.find(ctx, id)
	switch {
	case err != nil:
		return err
	case test.State == session.Ended:
		return session.ErrEnded
	case test.State == session.Starting || test.Call != nil:
		return session.ErrBusy
	}
	written, err := json.Marshal(handed{ending.Answer, ending.Abstains, order.cited(id, ending.Citations)})
	if err != nil {
		return fmt.Errorf("answer of a test: %w", err)
	}
	text := session.NewText(string(written))
	hash := wire.SHA256([]byte(ending.Answer))
	if ending.Answer != "" {
		if err = c.Proofs.Answered(ctx, test, hash); err != nil {
			return c.end(ctx, id, whole+noProof, err)
		}
	}
	reason := session.Done
	if ending.Limited {
		reason = session.Limit
	}
	_, err = c.Sessions.Change(ctx, id, func(changed *session.Session) error {
		return changed.Finish(reason, session.Answer{Text: text.ID, Hash: hash}, c.Now())
	}, text)
	return err
}

// cited returns the passages of the case behind the IDs that the agent has got. One that it has made up stays
// as it is, so that K08 sees it.
func (o Order) cited(test wire.ID, ids []wire.ID) []string {
	names := make(map[wire.ID]string, len(o.Passages))
	for _, passage := range o.Passages {
		names[nameOf(test, passage.ID)] = passage.ID
	}
	cited := make([]string, len(ids))
	for index, id := range ids {
		cited[index] = cmp.Or(names[id], string(id))
	}
	return cited
}
