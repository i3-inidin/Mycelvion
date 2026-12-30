// Package people has what run records know about the people behind them: a keyed hash that holds for one
// area and one calendar year (K12 LLD 4).
package people

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Period is an area in a calendar year (UTC). Every period has a hash key of its own, so the hashes of a
// person in two periods have nothing in common.
type Period struct {
	Area wire.Area
	Year int
}

// During returns the period of a moment.
func During(area wire.Area, moment time.Time) Period {
	return Period{area, moment.UTC().Year()}
}

// Hash stands for a person or a service account in the tables of run records.
type Hash []byte
