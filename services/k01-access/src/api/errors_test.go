package api

import "testing"

func TestThereAreWordsForEveryError(t *testing.T) {
	for _, entry := range Catalogue.Entries() {
		if found := messages[entry.PersonMessage]; found.German == "" || found.English == "" {
			t.Errorf("a person who meets %s reads %+v", entry.Code, found)
		}
	}
}
