// Package names seals the names of people with the data keys of K18 (K02 LLD 3.1). Every person has a
// key of their own: when it is destroyed, the names of this person are gone, also from backups.
package names

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// purpose is the key purpose of personal data in K02's database (K18 LLD 3).
const purpose = "k02.data"

// Vault seals and opens names. It implements directory.Vault.
type Vault struct {
	keys  *keys.Service
	index *index
}

// New returns a vault that uses the keys of the unit. The stored key is the one of the search index.
func New(service *keys.Service, stored IndexKey) *Vault {
	return &Vault{keys: service, index: &index{keys: service, stored: stored}}
}

// Seal implements directory.Vault.
func (v *Vault) Seal(
	ctx context.Context, person *directory.Person, names directory.Names,
) (*directory.SealedNames, error) {
	before := person.Names
	key, known, err := v.open(ctx, person)
	if err != nil {
		return nil, err
	}
	index, err := v.Index(ctx, person.Subject.Issuer, names.User)
	if err != nil {
		return nil, err
	}
	if before != nil && known == names && (before.Index == nil) == (index == nil) {
		return before, nil
	}
	text, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("encode names: %w", err)
	}
	data, err := key.Seal(text, place(person))
	if err != nil {
		return nil, fmt.Errorf("seal names: %w", err)
	}
	return &directory.SealedNames{Key: key.Key, Wrapped: key.Wrapped, Data: data, Index: index}, nil
}

// Open implements directory.Vault.
func (v *Vault) Open(ctx context.Context, person *directory.Person) (directory.Names, error) {
	_, names, err := v.open(ctx, person)
	return names, err
}

// Index implements directory.Vault. Without a user name there is nothing to find.
func (v *Vault) Index(ctx context.Context, issuer, user string) ([]byte, error) {
	if user == "" {
		return nil, nil
	}
	return v.index.of(ctx, issuer, user)
}

// open returns the key of a person and the names under it. A person without names gets a new key.
func (v *Vault) open(ctx context.Context, person *directory.Person) (*keys.DataKey, directory.Names, error) {
	var names directory.Names
	sealed := person.Names
	if sealed == nil {
		key, err := v.keys.NewDataKey(ctx, purpose, "", place(person))
		return key, names, err
	}
	key, err := v.keys.OpenDataKey(ctx, sealed.Key, sealed.Wrapped, place(person))
	if err != nil {
		return nil, names, err
	}
	text, err := key.Open(sealed.Data, place(person))
	if err != nil {
		return nil, names, fmt.Errorf("open names: %w", err)
	}
	if err := json.Unmarshal(text, &names); err != nil {
		return nil, names, fmt.Errorf("decode names: %w", err)
	}
	return key, names, nil
}

// place says to whom a key and what it seals belong, so that nothing opens in another row.
func place(person *directory.Person) string {
	return "person/" + string(person.Pseudonym) + "/names"
}
