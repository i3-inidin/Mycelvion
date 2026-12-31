// What only one installation knows about its people, e.g. the form of its customer numbers (K10 LLD 4.1).

package masking

import (
	"context"
	"regexp"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// byPattern is the kind of everything that a pattern finds.
const byPattern = "ID"

// Pattern is the form of something that says who somebody is.
type Pattern struct {
	// Area is the only area whose calls the pattern is for. Without it, it is for those of all areas.
	Area wire.Area
	Form *regexp.Regexp
}

// Guard finds what the calls of an installation have to hide.
type Guard struct {
	// Program finds what says everywhere who somebody is. Without its answer nothing can be masked.
	Program  Finder
	Patterns []Pattern
}

// In returns the finder for the calls of an area.
func (g Guard) In(area wire.Area) Finder {
	found := local{program: g.Program}
	for _, each := range g.Patterns {
		if each.Area == "" || each.Area == area {
			found.forms = append(found.forms, each.Form)
		}
	}
	return found
}

// local finds what the program finds, and what fits the patterns of an area.
type local struct {
	program Finder
	forms   []*regexp.Regexp
}

// Find implements Finder.
func (l local) Find(ctx context.Context, texts []string) ([][]Finding, error) {
	found, err := l.program.Find(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(found) != len(texts) {
		return nil, errMisfit
	}
	for index, text := range texts {
		for _, form := range l.forms {
			for _, place := range form.FindAllStringIndex(text, -1) {
				// A pattern can fit a place without a character, where there is nothing to hide.
				if start, end := place[0], place[1]; start < end {
					found[index] = append(found[index], Finding{Start: start, End: end, Kind: byPattern})
				}
			}
		}
	}
	return found, nil
}
