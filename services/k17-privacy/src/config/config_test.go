// Tests of the settings.

package config_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/config"
)

// read reads the given settings, by their names without the prefix.
func read(values map[string]string) (config.Config, error) {
	reader := settings.New("k17", func(name string) (string, bool) {
		value, found := values[name[len("MYCELVION_K17_"):]]
		return value, found
	})
	made, err := config.Read(reader)
	return made, errors.Join(err, reader.Err())
}

// whole returns settings that name every address and nothing optional but the unit for the directory.
func whole() map[string]string {
	both := map[string]string{
		"K02_ADDRESS": "https://k02", "FACTS_ADDRESS": "https://directory", "K09_ADDRESS": "https://k09",
		"K13_CHECKPOINT_ADDRESS": "https://k13-checkpoint", "K03_ADDRESS": "https://k03", "K10_ADDRESS": "https://k10",
		"CONTACT": " Data protection, room 12\n",
	}
	for _, each := range holders.All() {
		if each.Export != nil {
			both[strings.ToUpper(each.Component)+"_ADDRESS"] = "https://" + each.Component
		}
	}
	return both
}

func TestWhereK02AnswersQuestionsAboutPeople(t *testing.T) {
	both := whole()
	if made, err := read(both); err != nil || made.FactsAddress != "https://directory" ||
		made.HolderAddresses["k16"] != "https://k16" {
		t.Errorf("an own unit for the directory: %+v, %v", made, err)
	}
	delete(both, "FACTS_ADDRESS")
	if made, err := read(both); err != nil || made.FactsAddress != "https://k02" ||
		made.Contact != "Data protection, room 12" || made.Keep != 1096*24*time.Hour {
		t.Errorf("one unit for everything: %+v, %v", made, err)
	}
	both["KEEP_DAYS"] = "7"
	if _, err := read(both); err == nil {
		t.Error("a request goes while holders may still repeat their confirmation, and that is accepted")
	}
	delete(both, "KEEP_DAYS")
	both["FACTS_ADDRESS"] = "directory"
	if _, err := read(both); err == nil {
		t.Error("an address without https is accepted")
	}
	delete(both, "FACTS_ADDRESS")
	delete(both, "K16_ADDRESS")
	if _, err := read(both); err == nil {
		t.Error("nobody has said where K16 hands over data, and that is accepted")
	}
}

func TestUntilWhenLossesAreDealtWith(t *testing.T) {
	for value, taken := range map[string]bool{
		"2026-01-14T12:00:00.123Z": true, "2026-01-14": false, "yes": false,
		time.Now().Add(time.Hour).UTC().Format(time.RFC3339): false,
	} {
		given := whole()
		given["LOSSES_HANDLED_UNTIL"] = value
		if made, err := read(given); (err == nil) != taken || made.Handled.IsZero() == taken {
			t.Errorf("losses handled until %s: %s, %v", value, made.Handled, err)
		}
	}
}
