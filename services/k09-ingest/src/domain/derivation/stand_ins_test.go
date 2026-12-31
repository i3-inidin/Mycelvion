// Stand-ins for what every kind of work needs. They keep their state in memory and note each step. Those
// that only the vectors need are in embed_stand_ins_test.go.

package derivation_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

var problems = api.Catalogue

// waiting is a piece of work in the queue.
type waiting struct {
	knowledge.Job
	due   time.Time
	final bool
}

// standIns is what they share.
type standIns struct {
	// kind is the work that the worker does.
	kind     knowledge.Work
	object   *knowledge.Object
	revision *knowledge.Revision
	text     *derivation.Text
	queue    []*waiting
	choice   knowledge.Choice

	// faults are the errors of the steps that fail.
	faults map[string]error
	// meanwhile happens while a text is read.
	meanwhile func(ctx context.Context)

	// steps is what has happened, and setbacks what became of work that failed.
	steps    []string
	setbacks []knowledge.Setback
	saved    *knowledge.Derivative

	meaning
}

type (
	records   struct{ *standIns }
	originals struct{ *standIns }
	reading   struct{ *standIns }
	index     struct{ *standIns }
	chain     struct{ *standIns }
	gate      struct{ *standIns }
)

// newParts returns an item with a text and the work that its delivery left.
func newParts() *standIns {
	object := wire.NewID()
	return &standIns{
		kind:     knowledge.Derive,
		object:   &knowledge.Object{ID: object, Source: wire.NewID(), Area: "sales", Name: "a.txt", Revision: 3},
		revision: &knowledge.Revision{Object: object, Number: 3, MediaType: "text/plain", Place: "sales/a/1"},
		text: &derivation.Text{
			Blocks: []derivation.Block{{Text: "Trips", Heading: 1}, {Text: "Free."}}, Generator: "tika/4+passages/1",
			Complete: true,
		},
		queue:     []*waiting{{Job: knowledge.Job{Work: knowledge.Derive, Object: object, Revision: 3}}},
		choice:    knowledge.Choice{Change: 1, Settled: true},
		faults:    map[string]error{},
		meanwhile: func(context.Context) {},
	}
}

// work runs a worker for a time.
func (p *standIns) work(t *testing.T, during time.Duration) {
	t.Helper()
	service := &derivation.Service{
		Records: records{p}, Originals: originals{p}, Sealed: sealed{p}, Texts: reading{p}, Index: index{p},
		Vectors: vectors{p}, Models: models{p}, Classes: classes{p}, Chain: chain{p}, Gate: gate{p}, Problems: problems,
		Log: slog.New(slog.DiscardHandler),
	}
	ctx, end := context.WithCancel(t.Context())
	ended := make(chan error)
	go func() { ended <- service.Work(ctx, p.kind) }()
	time.Sleep(during)
	synctest.Wait()
	end()
	if err := <-ended; err != nil {
		t.Errorf("the worker ended with %v", err)
	}
}

// expect checks which steps there were.
func (p *standIns) expect(t *testing.T, steps ...string) {
	t.Helper()
	if !slices.Equal(p.steps, steps) {
		t.Errorf("steps\n%s\nexpected\n%s", strings.Join(p.steps, "\n"), strings.Join(steps, "\n"))
	}
}

// note notes a step and returns its fault.
func (p *standIns) note(step string, details ...any) error {
	p.steps = append(p.steps, strings.TrimSpace(step+" "+strings.TrimSpace(fmt.Sprintln(details...))))
	return p.faults[step]
}

func (records) Read(ctx context.Context, work func(ctx context.Context) error) error {
	return work(ctx)
}
func (records) Write(ctx context.Context, work func(ctx context.Context) error) error {
	return work(ctx)
}

func (r records) Hold(_ context.Context, _ wire.ID, name string) error { return r.note("hold", name) }

func (r records) Order(_ context.Context, work knowledge.Work, _ wire.ID, revision int) error {
	return r.note("order", work, revision)
}

func (r records) Take(_ context.Context, kind knowledge.Work, lease time.Duration) (*knowledge.Job, error) {
	if err := r.faults["take"]; err != nil {
		return nil, err
	}
	for _, each := range r.queue {
		if each.Work == kind && !each.final && !time.Now().Before(each.due) {
			each.Attempt++
			each.due = time.Now().Add(lease)
			job := each.Job
			return &job, nil
		}
	}
	return nil, nil
}

func (r records) Finish(_ context.Context, job knowledge.Job) error {
	r.queue = slices.DeleteFunc(r.queue, func(each *waiting) bool { return each.Job == job })
	return r.note("finish", job.Work)
}

func (r records) PutBack(ctx context.Context, job knowledge.Job, setback knowledge.Setback) error {
	r.setbacks = append(r.setbacks, setback)
	for _, each := range r.queue {
		if each.Job == job {
			each.due, each.final = time.Now().Add(setback.Pause), setback.Final
			if setback.Refused.Change > 0 && setback.Refused != r.choice {
				each.due = time.Now()
			}
		}
		if each.Job == job && setback.Excused {
			each.Attempt--
		}
	}
	return ctx.Err()
}

func (r records) Choice(context.Context) (knowledge.Choice, error) {
	return r.choice, r.faults["choice"]
}

func (records) Pending(context.Context) (map[knowledge.Work]knowledge.Pending, error) {
	return nil, nil
}

func (r records) Item(context.Context, wire.ID) (*knowledge.Object, error) {
	if r.object == nil {
		return nil, nil
	}
	now := *r.object
	return &now, nil
}

func (r records) Revision(context.Context, wire.ID, int) (*knowledge.Revision, error) {
	now := *r.revision
	return &now, nil
}

func (records) Begin(_ context.Context, area wire.Area) (knowledge.Partition, error) {
	return knowledge.Partition{Area: area, Generation: 1}, nil
}

func (r records) SaveText(
	_ context.Context, in knowledge.Partition, of knowledge.Input, made *knowledge.Derivative,
	passages []knowledge.Passage,
) error {
	r.saved = made
	return r.note("save", len(passages), "of revision", of.Revision, "in", in.Generation)
}

func (r records) Replaced(context.Context, knowledge.Partition, wire.ID) ([]wire.ID, error) {
	return []wire.ID{"old"}, nil
}

func (r records) Retire(_ context.Context, _ knowledge.Partition, _ wire.ID, passages []wire.ID) error {
	return r.note("retire", passages)
}

func (r records) Remains(context.Context, wire.ID) (knowledge.Remains, error) {
	return knowledge.Remains{
		Partitions: []knowledge.Partition{
			{Area: "sales", Generation: 1}, {Area: "sales", Generation: 2, Model: "words/1", Dimensions: 2},
		},
		Places: []string{"sales/a/1", "sales/a/2"},
	}, nil
}

func (r records) Removed(context.Context, wire.ID) error { return r.note("removed") }

func (o originals) Content(context.Context, *knowledge.Revision) ([]byte, error) {
	return []byte("content"), o.note("content")
}

func (o originals) Description(context.Context, *knowledge.Revision) (knowledge.Description, error) {
	return knowledge.Description{Title: "Rules"}, o.note("describe")
}

func (o originals) Remove(_ context.Context, place string) error { return o.note("delete", place) }

func (r reading) Read(ctx context.Context, content []byte, mediaType string) (*derivation.Text, error) {
	r.meanwhile(ctx)
	text := *r.text
	return &text, r.note("read", string(content), mediaType)
}

func (i index) Put(_ context.Context, _ knowledge.Partition, entries []knowledge.Entry) error {
	return i.note("put", len(entries), entries[0].Described.Title)
}

func (i index) Retire(_ context.Context, _ knowledge.Partition, passages []wire.ID) error {
	if !slices.Equal(passages, []wire.ID{"old"}) {
		return i.note("hide", len(passages), "new")
	}
	return i.note("hide", passages)
}

func (i index) Remove(_ context.Context, from knowledge.Partition, _ wire.ID) error {
	return i.note("clear", from.Generation)
}

func (c chain) Write(_ context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	return wire.EvidenceRef{Sequence: 5}, c.note("prove", entry.Type)
}

func (g gate) Check(callctx.Call) *problem.Problem {
	if halted, known := problem.As(g.faults["gate"]); known {
		return halted
	}
	return nil
}
