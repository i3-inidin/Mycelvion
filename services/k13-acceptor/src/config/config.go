// Package config reads the settings of the acceptor that not every unit has.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// Settings of the acceptor.
type Settings struct {
	// LogDirectory is the volume of the log. It belongs to this unit alone.
	LogDirectory string
	// CheckpointAddress is where k13-checkpoint answers for what it has signed.
	CheckpointAddress string
}

// Read returns the settings. Faults stay with the reader, which reports all of them together.
func Read(reader *config.Reader) Settings {
	return Settings{
		LogDirectory: reader.Text("LOG_DIR"), CheckpointAddress: reader.Address("K13_CHECKPOINT_ADDRESS"),
	}
}
