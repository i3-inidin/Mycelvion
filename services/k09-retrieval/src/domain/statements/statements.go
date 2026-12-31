// Package statements lets people say something about the knowledge of an area, and lets others review it
// (K09 LLD 2.2). Reading statements is a matter of package retrieval.
package statements

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/statement"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// Records keep the statements, and everything that they name.
type Records interface {
	Write(ctx context.Context, work func(ctx context.Context) error) error
	// Space returns a knowledge space of an area, or nil.
	Space(ctx context.Context, area wire.Area, id string) (*knowledge.Space, error)
	// HoldItems makes the current change the only one of these objects until it ends, and returns those that
	// are not deleted. HoldStatements does the same with statements.
	HoldItems(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error)
	HoldStatements(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error)
}

// Rights asks K03 about the person behind the call.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
}

// Texts seals what people write.
type Texts interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Service creates and reviews statements.
type Service struct {
	Records  Records
	Readings *retrieval.Service
	Rights   Rights
	Classes  retrieval.Classes
	Texts    Texts
	Changes  *statement.Service
	Problems *problem.Catalogue
}

// Author is the person behind a call, with what their token lets them do.
type Author struct {
	retrieval.Reader

	Person wire.Pseudonym
	// Writes are the knowledge spaces in which the token lets them write; nil means the whole area.
	Writes []string
}

// Decision is what a second person says about a statement. The JSON names are those of k09.retrieval.v1.
type Decision struct {
	Status        knowledge.Status `json:"status"`
	Justification string           `json:"justification"`
}

// Review carries out the decision of a second person, and returns the statement as it is afterwards. The
// same decision again changes nothing.
func (s *Service) Review(ctx context.Context, by Author, id wire.ID, wanted Decision) (*retrieval.Statement, error) {
	reading, err := s.Readings.Statement(ctx, by.Reader, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.writable(ctx, by, reading.Space); err != nil {
		return nil, err
	}
	reason, err := s.Texts.Seal(ctx, []byte(wanted.Justification), reading.ReasonPlace())
	if err != nil {
		return nil, err
	}
	ids, old := []wire.ID{id}, reading.Replaced()
	if old != "" {
		ids = append(ids, old)
	}
	var now knowledge.Statement
	err = s.Records.Write(ctx, func(ctx context.Context) error {
		held, err := s.Records.HoldStatements(ctx, ids)
		if err != nil {
			return err
		}
		now = held[id]
		if known, err := s.known(ctx, &now, by.Person, wanted); err != nil || known {
			return err
		}
		now.Status = wanted.Status
		now.Review = &knowledge.Review{By: by.Person, At: wire.Now().Time, Justification: reason}
		change := statement.Reviewed
		if wanted.Status == knowledge.Rejected {
			change = statement.Rejected
		}
		changed, err := s.Changes.Carry(ctx, replacing(statement.Step{Change: change, Statement: now}, held[old])...)
		if err != nil {
			return err
		}
		now = changed[0]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Readings.Show(ctx, reading, now)
}

// known reports whether the person has decided the same before, and returns an error when they cannot
// decide this.
func (s *Service) known(
	ctx context.Context, now *knowledge.Statement, person wire.Pseudonym, wanted Decision,
) (bool, error) {
	if now.Erased() {
		return false, s.Problems.New("invalid.not_found")
	}
	if now.Author == person {
		return false, s.Problems.New("conflict.second_person")
	}
	if last := now.Review; last != nil && last.By == person && now.Status == wanted.Status {
		reason, err := s.Texts.Open(ctx, last.Justification, now.ReasonPlace())
		if err != nil || bytes.Equal(reason, []byte(wanted.Justification)) {
			return err == nil, err
		}
	}
	if !now.CanBecome(wanted.Status) {
		return false, s.Problems.New("conflict.statement_state")
	}
	return false, nil
}

// writable returns a knowledge space if the person may write there. K03 is also asked about a space that
// does not exist, so that a refusal does not tell that.
func (s *Service) writable(ctx context.Context, by Author, id string) (*knowledge.Space, error) {
	if by.Writes != nil && !slices.Contains(by.Writes, id) {
		return nil, s.Problems.New("forbidden.denied",
			problem.WithCause(errors.New("the token does not let them write in "+id)))
	}
	classes, err := s.Classes.Catalogue()
	if err != nil {
		return nil, err
	}
	space, err := s.Records.Space(ctx, by.Area, id)
	if err != nil {
		return nil, err
	}
	asked := knowledge.Space{ID: id, Area: by.Area, DataClass: classes.Unlabelled().ID}
	if space != nil {
		asked = *space
	}
	err = s.Rights.Require(ctx, decision.Question{Action: "write", Resource: decision.Resource{
		Type: "KnowledgeSpace", ID: id, Attributes: map[string]any{
			"area": asked.Area, "data_class": asked.DataClass, "writers": asked.Writers,
		},
	}})
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, s.Problems.New("invalid.not_found")
	}
	return space, nil
}

// replacing adds to the change of a statement the end of the one whose place it takes with it. One that is
// worth more stays until this one is worth as much, and one that is not in force any more stays as it is.
func replacing(step statement.Step, old knowledge.Statement) []statement.Step {
	if !old.Status.InForce() || !step.Statement.Status.Reaches(old.Status) {
		return []statement.Step{step}
	}
	step.Replaces, old.Status = old.ID, knowledge.Invalid
	return []statement.Step{step, {Change: statement.Replaced, Statement: old}}
}
