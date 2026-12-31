// Where the secrets are kept, and what keeps them from being read there.

package secrets

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records are the secrets of the installation. No metadata is ever deleted, because evidence refers to
// it.
type Records interface {
	// All returns the secrets of an owner, or of everybody without one, in the order of their names. The
	// versions have neither values nor reasons.
	All(ctx context.Context, owner string) ([]Meta, error)
	// Versions returns every version of a secret, the newest first; there is none of an unknown one.
	Versions(ctx context.Context, secret Secret) ([]Version, error)
	// Use runs work on the versions of a secret that have a value. Nobody changes the secret until work
	// has ended. When it succeeds, the version whose number it returns counts as read.
	Use(ctx context.Context, secret Secret, work func(living []Version) (read int, err error)) error
	// Change runs work while nobody else uses or changes the secret. What work writes takes effect
	// together or not at all.
	Change(ctx context.Context, secret Secret, work func(book Book) error) error
}

// Book is one secret inside of a change.
type Book interface {
	// Versions returns every version, the newest first.
	Versions(ctx context.Context) ([]Version, error)
	// Keep stores a version as it is now.
	Keep(ctx context.Context, version Version) error
	// Announce tells the holder the news as soon as the change is in effect.
	Announce(ctx context.Context, news News) error
}

// Text is something that people have written, as K18 keeps it. The evidence chain has the hash.
type Text struct {
	Hash   wire.Hash
	Sealed []byte
}

// Seals seals values and texts, so that neither the database nor a backup of it tells what they are.
// Each can be opened only in its own place.
type Seals interface {
	SealValue(ctx context.Context, secret Secret, number int, value string) ([]byte, error)
	OpenValue(ctx context.Context, secret Secret, number int, sealed []byte) (string, error)
	SealText(ctx context.Context, text string) (Text, error)
	// OpenText returns a text. One that K18 has never had, because it knows a destruction only from the
	// evidence chain, is empty.
	OpenText(ctx context.Context, text Text) (string, error)
}
