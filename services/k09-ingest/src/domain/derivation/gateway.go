// Questions to the model gateway: under which purpose, for which area, and what becomes of a refusal.

package derivation

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// asking is the purpose of the questions. K03 decides about each of them, and it does not decide about
	// the purposes of the platform itself.
	asking = "ingest"
	// probe is the text with which indexes get their model. It says nothing about any item.
	probe = "Which model may have texts of this class?"
	// remembered is how long a refusal holds before the gateway is asked again, and nextTurn when an item
	// comes again whose vectors were refused.
	remembered = time.Hour
	nextTurn   = 24 * time.Hour
)

// model returns indexes with the model of their vectors. The first of them chooses it, and K10 decides
// which one it is: one that may have texts of the class that content without a label has. Questions have
// this class as well, and a model that may not have questions finds nothing.
func (s *Service) model(ctx context.Context, in knowledge.Partition) (knowledge.Partition, error) {
	if in.Model != "" {
		return in, nil
	}
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return in, err
	}
	made, err := s.ask(ctx, in, classes.Unlabelled().ID, []string{probe})
	if err != nil {
		return in, err
	}
	in.Model, in.Dimensions = made.Model, len(made.Each[0])
	return s.Records.ChooseModel(ctx, in)
}

// classOf returns the data class that an item has now. With a label that nobody can translate any more it
// has none, and until that changes nobody finds it anyway.
func (s *Service) classOf(of *shown) (string, error) {
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return "", err
	}
	class, known := of.source.ClassOf(of.object.Label, classes)
	if !known {
		return "", &postponed{nextTurn, s.Problems.New("invalid.label")}
	}
	return class.ID, nil
}

// ask gets the vectors of texts for the indexes of an area. The gateway proves every call that it refuses,
// and nothing that this unit does changes its answer. So one refusal holds for all items of the area with
// the same class, and they get their next turn a day later. Until then their words lead to them.
func (s *Service) ask(
	ctx context.Context, in knowledge.Partition, class string, texts []string,
) (*knowledge.Vectors, error) {
	about := refused{in.Area, in.Model, class}
	if reason := s.refusals.about(about); reason != nil {
		return nil, &postponed{nextTurn, reason}
	}
	call, _ := callctx.From(ctx)
	call.Purpose, call.Area = asking, in.Area
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	made, err := s.Models.Embed(ctx, in.Model, class, texts)
	if err == nil {
		return made, nil
	}
	if found := s.Problems.From(err); found.Class == problem.Forbidden {
		s.Log.WarnContext(ctx, "vectors are refused", "area", string(in.Area), "data_class", class,
			"model", in.Model, "code", found.Code, "error", err)
		s.refusals.note(about, err)
		return nil, &postponed{nextTurn, err}
	}
	return nil, err
}

// refused is what a refusal is about. Without a model it is about every one.
type refused struct {
	area  wire.Area
	model string
	class string
}

// refusals are the refusals of the gateway that still hold.
type refusals struct {
	mu   sync.Mutex
	last map[refused]refusal
}

// refusal is an answer of the gateway with its time.
type refusal struct {
	reason error
	at     time.Time
}

// about returns the reason of a refusal that still holds, or nil.
func (r *refusals) about(what refused) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if found, known := r.last[what]; known && time.Since(found.at) < remembered {
		return found.reason
	}
	return nil
}

// note remembers a refusal.
func (r *refusals) note(what refused, reason error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		r.last = map[refused]refusal{}
	}
	r.last[what] = refusal{reason, time.Now()}
}
