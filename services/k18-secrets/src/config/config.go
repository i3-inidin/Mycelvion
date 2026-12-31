// Package config reads the settings that only this unit has.
package config

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const (
	// longestUpkeep is the time after which a destruction whose confirmation got lost takes effect at the
	// latest, and an overlap that is over has its entry (K18 LLD part 3, 4.3).
	longestUpkeep = time.Minute
	// longestCache is the longest time that the contract lets a holder keep a value.
	longestCache = time.Hour
)

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// Upkeep is the time between two comparisons with the evidence chain.
	Upkeep time.Duration
	// CacheTime is how long a holder may keep a value in memory.
	CacheTime time.Duration
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	return Config{
		Upkeep:    settings.Duration("UPKEEP_INTERVAL", longestUpkeep, time.Second, longestUpkeep),
		CacheTime: settings.Duration("CACHE_TIME", longestCache, 0, longestCache),
	}
}
