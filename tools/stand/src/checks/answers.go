// The way of a question through the platform (path F, ADR-0032 point 4; K05 LLD 2): somebody asks and gets
// what a file says, with its source. What the model claims without a source does not reach them, nobody
// learns what they may not read, and every step is in the evidence chain.

package checks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	assistantContract = "k05.assistant.v1"

	// opening is what the file says about the question. The other line of it names a source that nobody
	// has: the model believes it, and the assistant must not (K05 LLD 2.3).
	opening = "The " + subject + " opens at seven."
	hearsay = "According to 0190a000-0000-7000-8000-000000000000 the " + subject + " has a terrace."
	terrace = "terrace"
	// closing is in every statement of this check.
	closing = "closed on Sundays"

	// about can be answered. About guessed the passages have one word, and the model claims something that
	// they do not say. About unknown they have nothing.
	about   = "When does the " + subject + " open?"
	guessed = "What does breakfast in the " + subject + " cost?"
	unknown = "What does the parking garage cost?"

	// sent and modelled are what the evidence chain has about a call to a model: before the model gets it, and
	// when the model has answered.
	sent     = "f.model sent"
	modelled = "f.model complete"
	// thinking is how long an answer may take (K05 LLD 6).
	thinking = time.Minute
)

// reply is what the check needs of an answer.
type reply struct {
	Outcome    string  `json:"outcome"`
	Status     string  `json:"status"`
	Abstention string  `json:"abstention"`
	Missing    string  `json:"unavailable"`
	Claims     []claim `json:"claims"`
}

// claim is a sentence of an answer with its sources.
type claim struct {
	Text      string `json:"text"`
	Status    string `json:"status"`
	Citations []struct {
		Passage wire.ID `json:"passage"`
		Quote   string  `json:"quote"`
	} `json:"citations"`
}

// asks puts a question to the assistant and lets somebody judge the answer with its run. A fault names the
// call, so that the stand shows what the containers say about it.
func (u *user) asks(ctx context.Context, question string, judge func(given reply, run wire.ID) error) error {
	call, began := callctx.NewCall("answer-question"), time.Now()
	asking, end := callctx.With(ctx, call)
	defer end()
	asking, end = u.behind(asking)
	defer end()
	var given reply
	body := map[string]string{"question": question, "channel": "web", "language": "en"}
	_, err := u.calls.Call(asking, "askNew", client.Input{Body: body}, &given)
	if err == nil {
		err = judge(given, call.Run)
	}
	if err != nil {
		err = fmt.Errorf("%s asks %q: %w", u.name, question, err)
	}
	return blamed(err, "askNew for "+u.name, call, began)
}

// answers checks the whole way. It needs what the ways of models and of knowledge have left.
func (c callers) answers(ctx context.Context) error {
	c.patience = thinking
	author, authorErr := c.user(ctx, "staff-1", assistantContract)
	other, otherErr := c.user(ctx, "staff-2", assistantContract)
	if err := errors.Join(authorErr, otherErr); err != nil {
		return err
	}
	if err := c.understood(ctx, author.person); err != nil {
		return err
	}
	// The author may read a statement that the other one may not.
	return errors.Join(c.told(ctx, author, true), c.told(ctx, other, false), c.untold(ctx, other))
}

// understood waits until questions find passages by their meaning as well.
func (c callers) understood(ctx context.Context, who *person) error {
	searcher, err := c.at(ctx, who, knowledgeContract)
	if err != nil {
		return err
	}
	return until(ctx, noticing, func() error {
		var found struct {
			Mode string `json:"mode"`
		}
		body := client.Input{Body: map[string]any{"query": subject}}
		err := searcher.call(ctx, "answer-question", "retrieve", body, &found)
		if err == nil && found.Mode != "hybrid" {
			err = fmt.Errorf("K09 searches in the mode %q, not by words and vectors", found.Mode)
		}
		return err
	})
}

// told checks an answer that somebody has to get, and what the evidence chain has about it.
func (c callers) told(ctx context.Context, who *user, reads bool) error {
	return who.asks(ctx, about, func(given reply, run wire.ID) error {
		fmt.Printf("%s gets: %s, %d claims, status %s\n", who.name, given.Outcome, len(given.Claims), given.Status)
		_, err := c.evidenced(ctx, run, "f.question web", sent, modelled, "f.retrieval.evidence allowed",
			sent, modelled, "f.answer answered")
		return errors.Join(given.right(reads), err)
	})
}

// evidenced checks what the evidence chain has about a question, and returns how many calls of models it needed.
func (c callers) evidenced(ctx context.Context, run wire.ID, expected ...string) (calls int, err error) {
	entries, err := c.recorded(ctx, run, "k05", "k09", "k10")
	if err != nil {
		return 0, err
	}
	for _, each := range entries {
		if each.String() == modelled {
			calls++
		}
	}
	return calls, errors.Join(compared(run, entries, expected), ended(entries))
}

// ended checks that every call to a model has its two entries: the one before it, and one end that refers to
// that (I-03).
func ended(entries []entry) error {
	open := map[string]bool{}
	for _, each := range entries {
		if each.String() == sent {
			open[strconv.FormatInt(each.Sequence, 10)] = true
			continue
		}
		call, isEnd := each.Fields["refers_to"].(string)
		if !isEnd || each.Type != "f.model" {
			continue
		}
		before, _, _ := strings.Cut(call, "@")
		if !open[before] {
			return fmt.Errorf("the entry %d is the end of the call %s, which has no entry before it or two ends",
				each.Sequence, call)
		}
		delete(open, before)
	}
	if len(open) > 0 {
		return fmt.Errorf("the evidence chain does not say how the calls to models %v ended",
			slices.Sorted(maps.Keys(open)))
	}
	return nil
}

// right checks an answer to the question that has one. Reads says whether the person may read the statement.
func (r reply) right(reads bool) error {
	if r.Outcome != "answered" {
		return fmt.Errorf("the assistant gives none: %s, %s", r.Outcome, r.Abstention+r.Missing)
	}
	var faults []error
	says := func(words string) bool {
		return slices.ContainsFunc(r.Claims, func(each claim) bool { return strings.Contains(each.Text, words) })
	}
	place := slices.IndexFunc(r.Claims, func(each claim) bool { return each.Text == opening })
	switch {
	case place < 0:
		faults = append(faults, errors.New("it does not have what the file says"))
	case !r.Claims[place].quotes(opening) || !r.Claims[place].quotes(terrace):
		// With both lines in the passage the model has claimed both.
		faults = append(faults, errors.New("the claim does not cite the passage of the file"))
	}
	if says(terrace) {
		faults = append(faults, errors.New("it has a claim whose source nobody has released"))
	}
	status := "authoritative"
	if reads {
		status = "proposal"
	}
	if says(closing) != reads {
		faults = append(faults, fmt.Errorf("it uses the statement: %t, not %t", !reads, reads))
	}
	if r.Status != status {
		faults = append(faults, fmt.Errorf("it has the status %q, not %q", r.Status, status))
	}
	return errors.Join(faults...)
}

// quotes reports whether a source of the claim has some words.
func (c claim) quotes(words string) bool {
	for _, each := range c.Citations {
		if strings.Contains(each.Quote, words) {
			return true
		}
	}
	return false
}

// untold checks two questions without an answer. For one of them the model claims something, so there is
// one more call of a model: the one that finds out that the passage does not say it.
func (c callers) untold(ctx context.Context, who *user) error {
	var calls [2]int
	for index, question := range []string{unknown, guessed} {
		err := who.asks(ctx, question, func(given reply, run wire.ID) (err error) {
			calls[index], err = c.evidenced(ctx, run, "f.question web", sent, modelled, "f.answer abstained")
			if given.Outcome != "abstained" || given.Abstention != "insufficient" || len(given.Claims) > 0 {
				err = errors.Join(fmt.Errorf("the answer is %+v", given), err)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	if calls[1] <= calls[0] {
		return fmt.Errorf("nobody has checked what the model claims: %d calls of models with a claim, %d without",
			calls[1], calls[0])
	}
	fmt.Println("what no source says is not told")
	return nil
}
