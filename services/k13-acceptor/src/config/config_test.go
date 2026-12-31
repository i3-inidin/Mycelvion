package config

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// read returns the settings of an acceptor that has what every one needs, and some more.
func read(more map[string]string) (Settings, error) {
	settings := map[string]string{"LOG_DIR": "/log", "K13_CHECKPOINT_ADDRESS": "https://k13-checkpoint:8443"}
	maps.Copy(settings, more)
	reader := config.New("k13", func(name string) (string, bool) {
		value, found := settings[strings.TrimPrefix(name, "MYCELVION_K13_")]
		return value, found
	})
	found, err := Read(reader)
	return found, errors.Join(err, reader.Err())
}

func TestWithoutPermissionNoEpochMayBegin(t *testing.T) {
	expected := Settings{LogDirectory: "/log", CheckpointAddress: "https://k13-checkpoint:8443"}
	if found, err := read(nil); err != nil || found != expected {
		t.Errorf("settings %+v, %v", found, err)
	}
}

func TestPermission(t *testing.T) {
	for _, reason := range []string{"backup_restore", "storage_loss"} {
		for _, ahead := range []time.Duration{-time.Hour, 0, time.Hour, 24*time.Hour - time.Minute} {
			end := time.Now().Add(ahead).UTC().Truncate(time.Second)
			found, err := read(map[string]string{
				"NEW_EPOCH": "2", "NEW_EPOCH_REASON": reason, "NEW_EPOCH_UNTIL": end.Format(time.RFC3339),
			})
			if expected := (chain.Permission{Epoch: 2, Reason: reason, Until: end}); err != nil ||
				found.NewEpoch != expected {
				t.Errorf("permission %+v, %v, expected %+v", found.NewEpoch, err, expected)
			}
		}
	}
}

func TestFaultsOfAPermission(t *testing.T) {
	soon, late := time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(25*time.Hour).Format(time.RFC3339)
	for name, test := range map[string]struct{ epoch, reason, until, setting string }{
		"no epoch":          {"", "storage_loss", soon, "NEW_EPOCH"},
		"no number":         {"two", "storage_loss", soon, "NEW_EPOCH"},
		"the first epoch":   {"1", "storage_loss", soon, "NEW_EPOCH"},
		"no reason":         {"2", "", soon, "NEW_EPOCH_REASON"},
		"an unknown reason": {"2", "because", soon, "NEW_EPOCH_REASON"},
		"no end":            {"2", "storage_loss", "", "NEW_EPOCH_UNTIL"},
		"no time":           {"2", "storage_loss", "tomorrow", "NEW_EPOCH_UNTIL"},
		"a late end":        {"2", "storage_loss", late, "NEW_EPOCH_UNTIL"},
	} {
		found, err := read(map[string]string{
			"NEW_EPOCH": test.epoch, "NEW_EPOCH_REASON": test.reason, "NEW_EPOCH_UNTIL": test.until,
		})
		if err == nil || !strings.Contains(err.Error(), "MYCELVION_K13_"+test.setting+" ") ||
			found.NewEpoch != (chain.Permission{}) {
			t.Errorf("%s: permission %+v, %v", name, found.NewEpoch, err)
		}
	}
}
