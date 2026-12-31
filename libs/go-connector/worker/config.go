// The settings that every connector has besides those of its adapter.

package worker

import (
	"time"

	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const day = 24 * time.Hour

// config has the settings of a worker.
type config struct {
	// ingest is the address of the unit that takes what connectors deliver.
	ingest string
	// interval lies between two syncs, and complete between two full ones.
	interval, complete time.Duration
	// atATime and largest bound the memory of the unit.
	atATime int
	largest int64
}

// read reads the settings; the reader keeps every fault it finds.
func read(reader *settings.Reader) config {
	return config{
		ingest:   reader.Address("K09_INGEST_ADDRESS"),
		interval: reader.Duration("SYNC_INTERVAL", 15*time.Minute, time.Second, day),
		complete: reader.Duration("FULL_SYNC_INTERVAL", 7*day, time.Hour, 90*day),
		atATime:  reader.Number("ITEMS_AT_A_TIME", 4, 1, 32),
		largest:  int64(reader.Number("ITEM_MB", 32, 1, 60)) << 20,
	}
}
