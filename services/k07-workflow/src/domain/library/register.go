// Registering a definition: checked here, kept by K04, admitted there by a second person (K07 LLD 2.1).

package library

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// acting is the path of K03 on which something is done. Every step of a run is on it.
const acting = "h"

// Order is a definition that somebody wants to have registered.
type Order struct {
	// Key makes a repeat harmless; K04 gets it with each change.
	Key string
	// Risk is the risk class of the entry. Only the first version of a name needs one.
	Risk string
	// Text is YAML.
	Text []byte
}

// Register checks a definition, registers it in K04 and asks for its admission. K07 keeps nothing of it. An
// attempt that has stopped between the changes in K04 goes on when the same definition comes again.
func (l *Library) Register(ctx context.Context, by Person, order Order) (Info, error) {
	made, err := l.read(order.Text)
	if err != nil {
		return Info{}, err
	}
	entry, err := l.entry(ctx, by, order, made)
	if err != nil {
		return Info{}, err
	}
	err = l.registry.Publish(ctx, order.Key, entry.ID, made)
	if errors.Is(err, ErrExists) {
		err = l.isSame(ctx, entry, made)
	}
	if err != nil {
		return Info{}, err
	}
	state, err := l.propose(ctx, by, order.Key, entry, made)
	if err != nil {
		return Info{}, err
	}
	return about(made, entry.ID, state), nil
}

// read returns the definition that a text describes, when it passes every check.
func (l *Library) read(text []byte) (*definition.Definition, error) {
	manifest, err := definition.FromYAML(text)
	if err != nil {
		return nil, err
	}
	made, err := definition.Read(manifest)
	if err != nil {
		return nil, err
	}
	current, err := l.catalogues.Catalogue()
	if err != nil {
		return nil, err
	}
	purpose, known := current.Purpose(made.Purpose)
	switch {
	case !known:
		return nil, definition.Problems{{Place: "/purpose", What: "the installation does not have it"}}
	case !slices.Contains(purpose.Paths, acting):
		return nil, definition.Problems{{Place: "/purpose", What: "nothing is done for it, only read or learned"}}
	}
	installed := definition.Classes{
		Ranks: map[string]int{}, Allowed: purpose.DataClasses, Unlabelled: current.Unlabelled().ID,
	}
	for _, class := range current.Classes() {
		installed.Ranks[class.ID] = class.Rank
	}
	if problems := made.CheckClasses(installed); len(problems) > 0 {
		return nil, problems
	}
	return made, nil
}

// entry returns the entry of a definition. The first version of a name makes it.
func (l *Library) entry(ctx context.Context, by Person, order Order, made *definition.Definition) (Entry, error) {
	found, err := l.registry.Find(ctx, by.Area, made.Name)
	if err != nil {
		return Entry{}, err
	}
	if found != nil {
		return *found, nil
	}
	if order.Risk == "" {
		return Entry{}, refusal.New(refusal.InvalidRequest, "risk_class: the first version of "+made.Name+" needs one")
	}
	return l.registry.Register(ctx, order.Key, NewEntry{
		Name: made.Name, Area: by.Area, Owner: by.ID, Purpose: made.Purpose, Risk: order.Risk,
	})
}

// isSame returns nil when K04 has exactly this definition under its number.
func (l *Library) isSame(ctx context.Context, entry Entry, made *definition.Definition) error {
	kept, err := l.registry.Manifest(ctx, entry.ID, made.Version)
	if err != nil {
		return err
	}
	if kept.Hash != made.Hash {
		return refusal.New(refusal.NotRegistered, "version: "+made.Version+" is registered with another content")
	}
	return nil
}

// propose asks for the admission of a version. That is not needed when it took over the admission of the
// version before it (K04 LLD 2.2), or when somebody has asked already.
func (l *Library) propose(
	ctx context.Context, by Person, key string, entry Entry, made *definition.Definition,
) (State, error) {
	admission, err := l.registry.Admission(ctx, by.Area, made.Name, made.Version)
	if err != nil {
		return "", err
	}
	if admission.State == Admitted || admission.State == Proposed {
		return admission.State, nil
	}
	return Proposed, l.registry.Propose(ctx, key, entry.ID, made.Version, by.Area)
}
