// How a holder gets its credential (K18 LLD part 3, 3).

package secrets

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Custody gives holders their credentials.
type Custody struct {
	records   Records
	seals     Seals
	chain     Chain
	problems  *problem.Catalogue
	cacheTime time.Duration
}

// NewCustody returns the custody of some secrets. The cache time is the longest that a holder may keep a
// value in memory.
func NewCustody(
	records Records, seals Seals, chain Chain, problems *problem.Catalogue, cacheTime time.Duration,
) *Custody {
	return &Custody{records, seals, chain, problems, cacheTime}
}

// Value is a credential as its holder gets it (SecretValue of the contract).
type Value struct {
	Ref     string         `json:"ref"`
	Kind    string         `json:"kind"`
	Value   string         `json:"value"`
	Expires wire.Timestamp `json:"expires,omitzero"`
	// CacheTime is how long the holder may keep the value, in seconds.
	CacheTime int `json:"cache_max_s"`
}

// Read returns the value of a version to the holder of a secret, or of the current one for zero. The
// evidence chain has the entry before (I-03). It is the same answer whether the reader is not the holder
// or there is nothing to read.
func (c *Custody) Read(ctx context.Context, reader string, secret Secret, number int) (*Value, error) {
	if reader != secret.Owner {
		return nil, refuse(ctx, c.chain, c.problems, Entry{Secret: secret, Refusal: NotOwner, Reader: reader})
	}
	var given Value
	err := c.records.Use(ctx, secret, func(living []Version) (int, error) {
		version := current(living)
		if number != 0 {
			version = find(living, number)
		}
		if version == nil || !version.isReadable(time.Now()) {
			return 0, c.problems.New("invalid.not_found")
		}
		value, err := c.seals.OpenValue(ctx, secret, version.Number, version.Sealed)
		if err != nil {
			return 0, err
		}
		entry := Entry{Secret: secret, Version: version.Number, Change: Reading, Reader: reader}
		if _, err := c.chain.Write(ctx, entry); err != nil {
			return 0, err
		}
		given = Value{
			Ref: fmt.Sprintf("secret/%s@%d", secret.ID(), version.Number), Kind: version.Kind, Value: value,
			Expires: version.Expires, CacheTime: c.lasts(version),
		}
		return version.Number, nil
	})
	if err != nil {
		return nil, err
	}
	return &given, nil
}

// lasts returns for how many seconds a holder may keep the value of a version: never longer than it can
// be read.
func (c *Custody) lasts(version *Version) int {
	span := c.cacheTime
	if version.State == Overlap {
		span = min(span, time.Until(version.ReadableUntil.Time))
	}
	return max(0, int(span/time.Second))
}
