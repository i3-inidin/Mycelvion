// Package config reads the settings that only this unit has.
package config

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const day = 24 * time.Hour

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// KnowledgeAddress, ModelsAddress, MemoryAddress and PrivacyAddress are where K09, K10, K12 and K17 are.
	KnowledgeAddress, ModelsAddress, MemoryAddress, PrivacyAddress string
	// Questions is how many a conversation takes.
	Questions int
	// Answers is how many are in work at a time, Waiting how many questions may stand in line behind them.
	Answers, Waiting int
	// AnswerTime is how long one answer may take.
	AnswerTime time.Duration
	// Retention is how long a conversation stays after its last question.
	Retention time.Duration
	// DeletionPause is the time between two rounds that delete what is due, and between two questions to K09
	// for what it has deleted.
	DeletionPause time.Duration
	// ComparisonPause is the time between two comparisons of everything that kept answers cite with K09.
	ComparisonPause time.Duration
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	return Config{
		KnowledgeAddress: settings.Address("K09_ADDRESS"),
		ModelsAddress:    settings.Address("K10_ADDRESS"),
		MemoryAddress:    settings.Address("K12_ADDRESS"),
		PrivacyAddress:   settings.Address("K17_ADDRESS"),
		Questions:        settings.Number("QUESTIONS", 50, 1, 200),
		Answers:          settings.Number("ANSWERS", 32, 1, 500),
		Waiting:          settings.Number("WAITING", 64, 0, 5000),
		AnswerTime:       settings.Duration("ANSWER_TIME", time.Minute, 15*time.Second, 5*time.Minute),
		Retention:        time.Duration(settings.Number("RETENTION_DAYS", 30, 1, 365)) * day,
		DeletionPause:    settings.Duration("DELETION_PAUSE", time.Minute, 100*time.Millisecond, time.Hour),
		ComparisonPause:  settings.Duration("COMPARISON_PAUSE", time.Hour, 100*time.Millisecond, day),
	}
}
