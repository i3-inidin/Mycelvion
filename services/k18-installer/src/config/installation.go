// The document that says where the installation answers.

package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
)

//go:embed generated/k18.installation.v1.json
var installationText []byte

// document is the contract of the file.
var document = contract.MustLoad(installationText)

// parse reads the file and checks it against the contract and what a schema cannot say.
func parse(text []byte) (installation.Installation, error) {
	var file struct {
		Installation string `json:"installation"`
		Units        []struct {
			Workload  string   `json:"workload"`
			Addresses []string `json:"addresses"`
		} `json:"units"`
		Database string `json:"database"`
		Events   string `json:"events"`
	}
	if err := document.CheckDocument(text); err != nil {
		return installation.Installation{}, fmt.Errorf("the file about the installation: %w", err)
	}
	if err := json.Unmarshal(text, &file); err != nil {
		return installation.Installation{}, fmt.Errorf("read the file about the installation: %w", err)
	}
	read := installation.Installation{Name: file.Installation, Database: file.Database, Events: file.Events}
	for _, each := range file.Units {
		if _, twice := read.Unit(each.Workload); twice {
			return installation.Installation{}, fmt.Errorf("%s stands twice in the file", each.Workload)
		}
		addresses := make([]*url.URL, len(each.Addresses))
		for index, address := range each.Addresses {
			parsed, err := url.Parse(address)
			if err != nil {
				return installation.Installation{}, fmt.Errorf("address of %s: %w", each.Workload, err)
			}
			addresses[index] = parsed
		}
		read.Units = append(read.Units, installation.Unit{Workload: each.Workload, Addresses: addresses})
	}
	return read, nil
}
