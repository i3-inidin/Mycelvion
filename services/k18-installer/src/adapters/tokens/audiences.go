// Package tokens knows the part of K02's configuration that follows from the units of a release.
package tokens

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// contract is that of K02's configuration.
const contract = "k02.configuration.v1"

// Compare says for each component how the configuration of K02 in a file differs from what the units need. It
// changes nothing. The file has to fit the contract of the same release, because K02 would not start with another.
func Compare(path string, units *installation.Installation) ([]installation.Item, error) {
	text, err := os.ReadFile(path) //nolint:gosec // the person who starts the program names the file
	if err != nil {
		return nil, fmt.Errorf("read the configuration of K02: %w", err)
	}
	listed, err := read(text, units)
	if err != nil {
		return nil, fmt.Errorf("K02 would not start with %s: %w", path, err)
	}
	needed := map[string][]string{}
	for _, each := range units.Audiences() {
		needed[each.Name] = each.For
	}
	names := slices.AppendSeq(slices.Collect(maps.Keys(needed)), maps.Keys(listed))
	slices.Sort(names)
	var items []installation.Item
	for _, name := range slices.Compact(names) {
		items = append(items, compared(name, needed[name], listed[name]))
	}
	return items, nil
}

// read returns for which components each one gets tokens by a configuration.
func read(text []byte, units *installation.Installation) (map[string][]string, error) {
	rules := units.Contract(contract)
	if rules == nil {
		return nil, errors.New("the package has no unit that reads " + contract)
	}
	if err := rules.CheckDocument(text); err != nil {
		return nil, err
	}
	var document struct {
		Audiences []installation.Audience `json:"audiences"`
	}
	if err := json.Unmarshal(text, &document); err != nil {
		return nil, err
	}
	listed := map[string][]string{}
	for _, each := range document.Audiences {
		if _, twice := listed[each.Name]; twice {
			return nil, fmt.Errorf("%s stands twice in audiences", each.Name)
		}
		listed[each.Name] = each.For
	}
	return listed, nil
}

// compared says how the entry of a component differs from what its unit needs.
func compared(name string, needed, listed []string) installation.Item {
	item := installation.Item{Name: "tokens of " + name, State: installation.Right}
	for _, each := range needed {
		if !slices.Contains(listed, each) {
			item.Differences = append(item.Differences, "for "+each+": missing")
		}
	}
	for _, each := range listed {
		if !slices.Contains(needed, each) {
			item.Differences = append(item.Differences, "for "+each+": not needed by any unit of this release")
		}
	}
	if len(item.Differences) > 0 {
		item.State = installation.Different
	}
	return item
}
