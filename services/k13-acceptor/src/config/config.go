// Package config reads the settings of the acceptor that not every unit has. The README explains them.
package config

import (
	"fmt"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

const (
	// backupRestore and storageLoss are the reasons that system.restore knows for a loss.
	backupRestore, storageLoss = "backup_restore", "storage_loss"
	// longest is how far ahead the end of a permission may be.
	longest = 24 * time.Hour
)

// Settings of the acceptor.
type Settings struct {
	// LogDirectory is the volume of the log. It belongs to this unit alone.
	LogDirectory string
	// CheckpointAddress is where k13-checkpoint answers for what it has signed.
	CheckpointAddress string
	// NewEpoch lets the chain go on without entries that are lost.
	NewEpoch chain.Permission
}

// Read returns the settings. The error is about the permission; the reader reports all other faults together.
func Read(reader *config.Reader) (Settings, error) {
	permission, err := readPermission(reader)
	return Settings{
		LogDirectory: reader.Text("LOG_DIR"), CheckpointAddress: reader.Address("K13_CHECKPOINT_ADDRESS"),
		NewEpoch: permission,
	}, err
}

// readPermission returns the permission to begin a new epoch. All of its three settings are there or none.
func readPermission(reader *config.Reader) (chain.Permission, error) {
	number, reason := reader.Optional("NEW_EPOCH", ""), reader.Optional("NEW_EPOCH_REASON", "")
	until := reader.Optional("NEW_EPOCH_UNTIL", "")
	if number == "" && reason == "" && until == "" {
		return chain.Permission{}, nil
	}
	epoch, err := strconv.ParseUint(number, 10, 31)
	if err != nil || epoch < 2 {
		return chain.Permission{}, fault("NEW_EPOCH", "must be the number of the next epoch, which is 2 or more")
	}
	if reason != backupRestore && reason != storageLoss {
		return chain.Permission{}, fault("NEW_EPOCH_REASON", "must be "+backupRestore+" or "+storageLoss)
	}
	end, err := time.Parse(time.RFC3339, until)
	if err != nil || time.Until(end) > longest {
		return chain.Permission{}, fault("NEW_EPOCH_UNTIL",
			"must be a time such as 2027-01-04T10:00:00Z, at most 24 hours ahead")
	}
	return chain.Permission{Epoch: epoch, Reason: reason, Until: end}, nil
}

// fault says what is wrong with a setting, by its full name and without its value.
func fault(name, text string) error {
	return fmt.Errorf("MYCELVION_K13_%s %s", name, text)
}
