// Package names seals the names of people with the data keys of K18 (K02 LLD 3.1). Every person has a
// key of their own, which is in the database only wrapped and goes with the names when they are erased.
package names

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// purpose is the key purpose of personal data in K02's database (K18 LLD 3).
const purpose = "k02.data"

// Vault seals and opens names. It implements directory.Vault.
type Vault struct {
	keys *keys.Service
	// index makes the values by which people are found and the fingerprints of their names.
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
	made, err := v.seal(ctx, person, names)
	return made, halted(err)
}

// halted adds ErrNamesHalted to the error of K18 that says that the key itself is halted. The names wait for the
// end of that. No other failure of K18 counts as this.
func halted(err error) error {
	if KeyHalted(err) && !errors.Is(err, directory.ErrNamesHalted) {
		return fmt.Errorf("%w: %w", directory.ErrNamesHalted, err)
	}
	return err
}

// KeyHalted reports whether an error of K18 says that the key itself is halted.
func KeyHalted(err error) bool {
	received, answered := client.Received(err)
	return answered && received.Code == "k18.halted.halt"
}

// seal does the work of Seal. A fingerprint tells whether the names are the same: a listing of an IDM asks
// this for everybody, and must not need the key of every person for it.
func (v *Vault) seal(
	ctx context.Context, person *directory.Person, names directory.Names,
) (*directory.SealedNames, error) {
	text, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("encode names: %w", err)
	}
	made := &directory.SealedNames{}
	if made.Fingerprint, err = v.index.of(ctx, string(text), place(person)); err != nil {
		return nil, err
	}
	if before := person.Names; before != nil && bytes.Equal(before.Fingerprint, made.Fingerprint) {
		return before, nil
	}
	if made.Index, err = v.Index(ctx, person.Subject.Issuer, names.User); err != nil {
		return nil, err
	}
	key, _, err := v.open(ctx, person)
	if err != nil {
		return nil, err
	}
	if made.Data, err = key.Seal(text, place(person)); err != nil {
		return nil, fmt.Errorf("seal names: %w", err)
	}
	made.Key, made.Wrapped = key.Key, key.Wrapped
	return made, nil
}

// Open implements directory.Vault.
func (v *Vault) Open(ctx context.Context, person *directory.Person) (directory.Names, error) {
	_, names, err := v.open(ctx, person)
	return names, halted(err)
}

// Index implements directory.Vault. Without a user name there is nothing to find.
func (v *Vault) Index(ctx context.Context, issuer, user string) ([]byte, error) {
	if user == "" {
		return nil, nil
	}
	// The same name at another issuer has another value, so that the index does not say whether two
	// people have the same name.
	return v.index.of(ctx, strings.ToLower(user), indexPlace+"/"+issuer)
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
