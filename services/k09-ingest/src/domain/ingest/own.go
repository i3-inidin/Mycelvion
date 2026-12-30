// What a connector asks before it delivers: which source is its own, and what K09 has of it already (LLD
// part 2, 1).

package ingest

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Own is the source of a connector, in the form of the contract (OwnSource).
type Own struct {
	ID       wire.ID        `json:"id"`
	Standard string         `json:"standard"`
	Mode     knowledge.Mode `json:"rights_mode"`
	Live     bool           `json:"live"`
	Stopped  bool           `json:"stopped"`
	Changed  wire.Timestamp `json:"changed"`
}

// Own returns the source that a connector delivers for.
func (s *Service) Own(ctx context.Context, connector string) (*Own, error) {
	source, err := s.Records.SourceOf(ctx, connector)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, s.Problems.New("invalid.not_found")
	}
	return &Own{
		ID: source.ID, Standard: source.Standard, Mode: source.Mode, Live: source.AsksLive(), Stopped: source.Stopped,
		Changed: wire.At(source.Changed),
	}, nil
}

// Held returns the next items that K09 has of the source of a connector.
func (s *Service) Held(
	ctx context.Context, connector string, source, after wire.ID, limit int,
) (items []knowledge.Held, err error) {
	err = s.Records.Read(ctx, func(ctx context.Context) error {
		if _, err := s.source(ctx, connector, source); err != nil {
			return err
		}
		items, err = s.Records.Held(ctx, source, after, limit)
		return err
	})
	return items, err
}
