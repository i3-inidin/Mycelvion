// Which workflows somebody may start, and the definitions behind them. K07 checks each one again when it loads
// it, because K04 also takes manifests of workflows from others (K07 LLD 2.1).

package library

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
)

// room is how many definitions K07 has in memory at most. When there are more, it reads them again.
const room = 1000

// Manifest is the definition in a version, as K04 keeps it.
type Manifest struct {
	Text jsontext.Value `json:"manifest"`
	Hash wire.Hash      `json:"manifest_hash"`
}

// Offered returns the definitions that a person may start in their area, by their names.
func (l *Library) Offered(ctx context.Context, by Person) ([]Info, error) {
	entries, err := l.registry.Entries(ctx, by.Area)
	if err != nil {
		return nil, err
	}
	startable, err := l.rights.MayStart(ctx, by.Area, entries)
	if err != nil {
		return nil, err
	}
	offered := []Info{}
	for _, entry := range startable {
		admission, err := l.registry.Admission(ctx, by.Area, entry.Name, "")
		if err != nil {
			return nil, err
		}
		if admission.State != Admitted {
			continue
		}
		made, err := l.load(ctx, admission)
		if err != nil {
			return nil, err
		}
		if made != nil && made.Trigger == nil {
			offered = append(offered, about(made, entry.ID, Admitted))
		}
	}
	slices.SortFunc(offered, func(a, b Info) int { return strings.Compare(a.Name, b.Name) })
	return offered, nil
}

// load returns the definition that is admitted, or nil when it does not pass the checks of K07.
func (l *Library) load(ctx context.Context, admission Admission) (*definition.Definition, error) {
	if made, known := l.shelf.get(admission.Hash); known {
		return made, nil
	}
	kept, err := l.registry.Manifest(ctx, admission.Entry, admission.Version)
	if err != nil {
		return nil, err
	}
	if kept.Hash != admission.Hash {
		return nil, fmt.Errorf("K04 has admitted another text as version %s of %s", admission.Version, admission.Entry)
	}
	made, err := definition.Read(kept.Text)
	var problems definition.Problems
	switch {
	case errors.As(err, &problems):
		l.log.LogAttrs(ctx, slog.LevelWarn, "an admitted workflow does not pass the checks, so nobody can start it",
			slog.String("entry", string(admission.Entry)), slog.String("version", admission.Version),
			slog.String("problems", problems.Error()))
		made = nil
	case err != nil:
		return nil, err
	case made.Hash != admission.Hash:
		return nil, fmt.Errorf("version %s of %s does not have its hash", admission.Version, admission.Entry)
	}
	l.shelf.put(admission.Hash, made)
	return made, nil
}

// shelf keeps definitions by the hash of their text, because a version never changes. One that does not pass
// the checks is there as nil.
type shelf struct {
	mu   sync.Mutex
	made map[wire.Hash]*definition.Definition
}

// get returns a definition and whether it was loaded before.
func (s *shelf) get(hash wire.Hash) (*definition.Definition, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	made, known := s.made[hash]
	return made, known
}

// put keeps a definition.
func (s *shelf) put(hash wire.Hash, made *definition.Definition) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.made == nil || len(s.made) >= room {
		s.made = map[wire.Hash]*definition.Definition{}
	}
	s.made[hash] = made
}
