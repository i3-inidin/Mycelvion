package config

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica"
)

const three = "k14-1:8443,k14-2:8443, k14-3:8443"

// all returns the settings and everything that is wrong with them.
func all(profile string, settings map[string]string) (Settings, error) {
	reader := config.New("k14", func(name string) (string, bool) {
		value, found := settings[strings.TrimPrefix(name, "MYCELVION_K14_")]
		return value, found
	})
	found, err := Read(reader, profile)
	return found, errors.Join(err, reader.Err())
}

// read returns what the settings say about the cluster.
func read(profile string, settings map[string]string) (replica.Settings, error) {
	found, err := all(profile, settings)
	return found.Cluster, err
}

func TestObservation(t *testing.T) {
	settings := map[string]string{"DATA_DIR": "/data"}
	found, err := all(development, settings)
	if err != nil || found.Minutes != 15 || found.InstallationMinutes != 60 {
		t.Errorf("settings %+v, %v", found, err)
	}
	settings["OBSERVATION_MINUTES"], settings["OBSERVATION_INSTALLATION_MINUTES"] = "5", "1440"
	found, err = all(development, settings)
	if err != nil || found.Minutes != 5 || found.InstallationMinutes != 1440 {
		t.Errorf("settings %+v, %v", found, err)
	}
}

// The operator can only shorten the times of the design.
func TestSilence(t *testing.T) {
	settings := map[string]string{"DATA_DIR": "/data"}
	found, err := all(development, settings)
	if err != nil || found.EvidenceSilence != 30*time.Second || found.KeysSilence != time.Minute {
		t.Errorf("settings %+v, %v", found, err)
	}
	settings["EVIDENCE_SILENCE"], settings["KEYS_SILENCE"] = "15s", "20s"
	found, err = all(development, settings)
	if err != nil || found.EvidenceSilence != 15*time.Second || found.KeysSilence != 20*time.Second {
		t.Errorf("settings %+v, %v", found, err)
	}
	settings["EVIDENCE_SILENCE"], settings["KEYS_SILENCE"] = "31s", "5s"
	_, err = all(development, settings)
	for _, name := range []string{"EVIDENCE_SILENCE", "KEYS_SILENCE"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
}

// K19 belongs to an installation only when the operator says where it is.
func TestActionTokens(t *testing.T) {
	settings := map[string]string{"DATA_DIR": "/data"}
	found, err := all(development, settings)
	if err != nil || found.ActionTokens != "" || found.Cluster.Revoke {
		t.Errorf("settings %+v, %v", found, err)
	}
	settings["K19_ADDRESS"] = "https://k19:8443/"
	found, err = all(development, settings)
	if err != nil || found.ActionTokens != "https://k19:8443" || !found.Cluster.Revoke {
		t.Errorf("settings %+v, %v", found, err)
	}
	settings["K19_ADDRESS"] = "k19:8443"
	if _, err = all(development, settings); err == nil || !strings.Contains(err.Error(), "K19_ADDRESS") {
		t.Errorf("an address without https is accepted: %v", err)
	}
}

func TestSingleInstance(t *testing.T) {
	found, err := read(development, map[string]string{"DATA_DIR": "/data"})
	if err != nil {
		t.Fatal(err)
	}
	if found.Node != "1" || len(found.Nodes) != 1 || found.Listen != ":8444" || found.Directory != "/data" {
		t.Errorf("settings %+v", found)
	}
	if found.Form.AfterLoss || !found.Form.Until.Equal(always) {
		t.Errorf("permission %+v", found.Form)
	}
}

func TestSeveralInstances(t *testing.T) {
	settings := map[string]string{
		"DATA_DIR": "/data", "INSTANCES": three, "INSTANCE": "2", "RAFT_LISTEN": ":9444",
	}
	found, err := read("standard", settings)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"1": "k14-1:9444", "2": "k14-2:9444", "3": "k14-3:9444"}
	if found.Node != "2" || !maps.Equal(found.Nodes, expected) || !found.Form.Until.IsZero() {
		t.Errorf("settings %+v", found)
	}
	settings["RAFT_INSTANCES"] = "10.0.0.1:1,10.0.0.2:2,10.0.0.3:3"
	if found, err = read("standard", settings); err != nil || found.Nodes["3"] != "10.0.0.3:3" {
		t.Errorf("settings %+v, %v", found, err)
	}
}

func TestPermission(t *testing.T) {
	end := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	for form, afterLoss := range map[string]bool{firstStart: false, afterLoss: true} {
		found, err := read("standard", map[string]string{
			"DATA_DIR": "/data", "INSTANCES": three, "INSTANCE": "1",
			"FORM": form, "FORM_UNTIL": end.Format(time.RFC3339),
		})
		if err != nil || found.Form.AfterLoss != afterLoss || !found.Form.Until.Equal(end) {
			t.Errorf("%s: %+v, %v", form, found.Form, err)
		}
	}
}

// Every fault names the setting it is about.
func TestFaults(t *testing.T) {
	soon := time.Now().Add(time.Hour).Format(time.RFC3339)
	late := time.Now().Add(longest + time.Hour).Format(time.RFC3339)
	cases := map[string]struct {
		change map[string]string
		about  string
	}{
		"no volume":                 {map[string]string{"DATA_DIR": ""}, "DATA_DIR"},
		"single instance":           {map[string]string{"INSTANCES": ""}, "INSTANCES"},
		"two instances":             {map[string]string{"INSTANCES": "a:1,b:1"}, "INSTANCES"},
		"instance without a port":   {map[string]string{"INSTANCES": "a:1,b:1,c"}, "INSTANCES"},
		"instance named twice":      {map[string]string{"INSTANCES": "a:1,b:1,a:2"}, "INSTANCES"},
		"no number":                 {map[string]string{"INSTANCE": ""}, "INSTANCE"},
		"number of nobody":          {map[string]string{"INSTANCE": "4"}, "INSTANCE"},
		"port of nobody":            {map[string]string{"RAFT_LISTEN": "8444"}, "RAFT_LISTEN"},
		"one address missing":       {map[string]string{"RAFT_INSTANCES": "a:1,b:1"}, "RAFT_INSTANCES"},
		"unknown permission":        {map[string]string{"FORM": "yes", "FORM_UNTIL": soon}, "FORM"},
		"permission without an end": {map[string]string{"FORM": firstStart}, "FORM_UNTIL"},
		"end without a permission":  {map[string]string{"FORM_UNTIL": soon}, "FORM"},
		"permission for ever":       {map[string]string{"FORM": firstStart, "FORM_UNTIL": late}, "FORM_UNTIL"},
		"no observation":            {map[string]string{"OBSERVATION_MINUTES": "0"}, "OBSERVATION_MINUTES"},
	}
	for name, example := range cases {
		settings := map[string]string{"DATA_DIR": "/data", "INSTANCES": three, "INSTANCE": "1"}
		maps.Copy(settings, example.change)
		_, err := read("standard", settings)
		if err == nil || !strings.Contains(err.Error(), "MYCELVION_K14_"+example.about+" ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
