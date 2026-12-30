// Package config reads the settings that only this unit has.
package config

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const day = 24 * time.Hour

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// PrivacyAddress is where K17 is.
	PrivacyAddress string
	// Questions is how many a conversation takes.
	Questions int
	// Retention is how long a conversation stays after its last question.
	Retention time.Duration
	// DeletionPause is the time between two rounds that delete what is due.
	DeletionPause time.Duration
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	return Config{
		PrivacyAddress: settings.Address("K17_ADDRESS"),
		Questions:      settings.Number("QUESTIONS", 50, 1, 200),
		Retention:      time.Duration(settings.Number("RETENTION_DAYS", 30, 1, 365)) * day,
		DeletionPause:  settings.Duration("DELETION_PAUSE", time.Minute, 100*time.Millisecond, time.Hour),
	}
}
