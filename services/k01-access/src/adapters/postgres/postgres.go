// Package postgres keeps what K01 has to remember between two requests in the unit's own database (K01
// LLD part 4, 2 and 3). The values that browsers show are not in it, only their hashes, and whatever
// could open something at another component is sealed with a key of K18.
package postgres

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects the unit with its database and brings the schema to this version. The requests of people
// from K17 have tables of their own there.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "", privacy.Tables())
}

// hashed returns what the database knows of a value. The values are random and long, so nobody can find
// one by its hash.
func hashed(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}
