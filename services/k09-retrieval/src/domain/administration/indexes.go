// The indexes of an area: how they are, and work for them that was given up.

package administration

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Indexes are the indexes of an area as administrators see them, in the form of the contract.
type Indexes struct {
	Generation int                 `json:"generation"`
	Model      string              `json:"model,omitzero"`
	Work       []Left              `json:"work"`
	GivenUp    []knowledge.GivenUp `json:"given_up"`
}

// Left is how much work of a kind is left.
type Left struct {
	Work    knowledge.Work `json:"kind"`
	Waiting int            `json:"waiting"`
	Refused int            `json:"refused"`
	GivenUp int            `json:"given_up"`
}

// indexEntry has the fields of the evidence type k09.index.
type indexEntry struct {
	Area   wire.Area      `json:"area"`
	Change string         `json:"change"`
	Work   knowledge.Work `json:"work,omitzero"`
	Source wire.ID        `json:"source,omitzero"`
	Reason string         `json:"reason,omitzero"`
	Count  int            `json:"count"`
}

// Indexes returns the indexes of an area as they are at one moment.
func (s *Service) Indexes(ctx context.Context, area wire.Area) (*Indexes, error) {
	found := &Indexes{}
	err := s.Records.Read(ctx, func(ctx context.Context) error {
		in, err := s.Records.Partition(ctx, area)
		if err != nil {
			return err
		}
		found.Generation, found.Model = in.Generation, in.Model
		pending, err := s.Records.PendingOf(ctx, area)
		if err != nil {
			return err
		}
		for _, kind := range knowledge.Works {
			left := pending[kind]
			found.Work = append(found.Work, Left{kind, left.Waiting, left.Refused, left.GivenUp})
		}
		found.GivenUp, err = s.Records.GivenUp(ctx, area)
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// RepeatWork orders work of an area again that was given up, and returns how much it was. The caller's
// transaction ends without effect when the proof fails (I-03). Where there is nothing to do, there is
// nothing to prove.
func (s *Service) RepeatWork(ctx context.Context, area wire.Area, which knowledge.WorkSelection) (int, error) {
	count, err := s.Records.Repeat(ctx, area, which)
	if err != nil || count == 0 {
		return 0, err
	}
	_, err = s.Chain.Write(ctx, evidence.Entry{Type: "k09.index", Fields: indexEntry{
		area, "repeated", which.Work, which.Source, which.Reason, count,
	}})
	return count, err
}
