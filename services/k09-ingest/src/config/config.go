// Package config reads the settings of the unit.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// metadata is the space that a request has for everything besides the content of an item.
const metadata = 1 << 20

// Config has the settings of the unit.
type Config struct {
	// BodyLimit bounds the bytes of a request.
	BodyLimit int64
	// InFlight bounds the requests at a time, and with them the memory of the unit.
	InFlight int
	// Backlog is how much work may wait for the derivation before no new content is taken.
	Backlog int
	// Workers is how much of this work the unit does at a time, of each kind. Without any it leaves the work
	// to other instances.
	Workers int
}

// Read reads the settings; the reader keeps every fault it finds.
func Read(reader *config.Reader) Config {
	return Config{
		// The companion before the store takes at most 64 MB.
		BodyLimit: int64(reader.Number("ITEM_MB", 32, 1, 60))<<20 + metadata,
		InFlight:  reader.Number("ITEMS_AT_A_TIME", 16, 1, 256),
		Backlog:   reader.Number("BACKLOG", 10_000, 1, 10_000_000),
		Workers:   reader.Number("WORKERS", 2, 0, 32),
	}
}
