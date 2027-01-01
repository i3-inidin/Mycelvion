// What Prepare and CheckRights say about each thing they look at.

package transport

import (
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
)

// State is what became of an item.
type State string

const (
	// Made means that it was missing and is there now.
	Made State = "made"
	// Right means that it was there with exactly the settings it has to have.
	Right State = "right"
	// Different means that it was there with other settings, and still has them.
	Different State = "different"
	// Unknown means that nobody could find out. The error that comes with it says why.
	Unknown State = "unknown"
)

// Item is a stream or a consumer after Prepare, or what else somebody looked at.
type Item struct {
	// Name says what it is, e.g. "stream k13".
	Name  string
	State State
	// Differences are the settings that are not as they have to be.
	Differences []string
}

// String returns the item as one line for people.
func (i Item) String() string {
	line := i.Name + ": " + string(i.State)
	if len(i.Differences) > 0 {
		line += " (" + strings.Join(i.Differences, "; ") + ")"
	}
	return line
}

// streamDifferences compares a stream with what it has to be.
func streamDifferences(found, wanted jetstream.StreamConfig) []string {
	found.Metadata = withoutServer(found.Metadata)
	return differences(found, wanted)
}

// consumerDifferences compares a consumer with what it has to be.
func consumerDifferences(found, wanted jetstream.ConsumerConfig) []string {
	found.Metadata = withoutServer(found.Metadata)
	return differences(found, wanted)
}

// withoutServer returns the metadata without the entries that the server makes about its own version.
func withoutServer(metadata map[string]string) map[string]string {
	kept := maps.Clone(metadata)
	maps.DeleteFunc(kept, func(name, _ string) bool { return strings.HasPrefix(name, "_nats.") })
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// differences names every setting of a configuration that differs from the wanted one, also those that
// nobody here sets: a stream that copies its events to other subjects is not the right one.
func differences[T jetstream.StreamConfig | jetstream.ConsumerConfig](found, wanted T) []string {
	var names []string
	have, want := reflect.ValueOf(found), reflect.ValueOf(wanted)
	for index := range have.NumField() {
		is, must := have.Field(index).Interface(), want.Field(index).Interface()
		if !reflect.DeepEqual(is, must) {
			names = append(names, fmt.Sprintf("%s is %+v, not %+v", have.Type().Field(index).Name, is, must))
		}
	}
	return names
}
