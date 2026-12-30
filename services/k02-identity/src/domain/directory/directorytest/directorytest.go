// Package directorytest gives tests a directory without a database and without keys.
package directorytest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// People keeps people in memory. It implements directory.People.
type People struct {
	All map[directory.Subject]directory.Person
	// Kinds are the changes in their order.
	Kinds []directory.Kind
	// Before runs ahead of every Save, to change something at the same time.
	Before func()
}

// NewPeople returns a memory without anybody.
func NewPeople() *People {
	return &People{All: map[directory.Subject]directory.Person{}}
}

// Find implements directory.People.
func (p *People) Find(_ context.Context, subject directory.Subject) (*directory.Person, error) {
	person, known := p.All[subject]
	if !known {
		return nil, nil
	}
	return &person, nil
}

// Get implements directory.People.
func (p *People) Get(_ context.Context, pseudonym wire.Pseudonym) (*directory.Person, error) {
	for _, person := range p.All {
		if person.Pseudonym == pseudonym {
			return &person, nil
		}
	}
	return nil, nil
}

// Indexed implements directory.People.
func (p *People) Indexed(_ context.Context, issuer string, index []byte) ([]directory.Person, error) {
	return slices.DeleteFunc(p.present(issuer), func(person directory.Person) bool {
		return !bytes.Equal(person.Names.Index, index)
	}), nil
}

// List implements directory.People.
func (p *People) List(
	_ context.Context, issuer string, page directory.Page,
) ([]directory.Person, int, error) {
	found := p.present(issuer)
	rest := found[min(page.Skip, len(found)):]
	return rest[:min(page.Limit, len(rest))], len(found), nil
}

// present returns the people of an issuer who have not left, by their pseudonyms.
func (p *People) present(issuer string) []directory.Person {
	found := slices.DeleteFunc(slices.Collect(maps.Values(p.All)), func(person directory.Person) bool {
		return person.Subject.Issuer != issuer || person.Left()
	})
	slices.SortFunc(found, func(a, b directory.Person) int { return cmp.Compare(a.Pseudonym, b.Pseudonym) })
	return found
}

// Save implements directory.People.
func (p *People) Save(_ context.Context, change directory.Change) (*directory.Person, error) {
	if p.Before != nil {
		p.Before()
	}
	known, version := p.All[change.After.Subject], int64(0)
	if change.Before != nil {
		version = change.Before.Version
	}
	if known.Version != version {
		return nil, directory.ErrMeanwhile
	}
	change.After.Version++
	change.After.Updated = time.Now()
	if change.Before == nil {
		change.After.Created = change.After.Updated
	}
	p.All[change.After.Subject] = change.After
	p.Kinds = append(p.Kinds, change.Kinds()...)
	return &change.After, nil
}

// Vault leaves names as they are. It implements directory.Vault.
type Vault struct{ Failure error }

// Seal implements directory.Vault.
func (v Vault) Seal(
	ctx context.Context, person *directory.Person, names directory.Names,
) (*directory.SealedNames, error) {
	if person.Names != nil {
		if known, _ := v.Open(ctx, person); known == names {
			return person.Names, v.Failure
		}
	}
	text, err := json.Marshal(names)
	index, _ := v.Index(ctx, person.Subject.Issuer, names.User)
	return &directory.SealedNames{Data: text, Index: index}, errors.Join(v.Failure, err)
}

// Open implements directory.Vault.
func (v Vault) Open(_ context.Context, person *directory.Person) (names directory.Names, err error) {
	err = json.Unmarshal(person.Names.Data, &names)
	return names, errors.Join(v.Failure, err)
}

// Index implements directory.Vault.
func (v Vault) Index(_ context.Context, issuer, user string) ([]byte, error) {
	if user == "" {
		return nil, v.Failure
	}
	return []byte(issuer + " " + strings.ToLower(user)), v.Failure
}
