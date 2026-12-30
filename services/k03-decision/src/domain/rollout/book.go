// The rules in force in memory. Questions are answered from here, never from the store. Which rules apply
// can change with every question, because the operator can switch a feature off.

package rollout

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// Book has the rules in force in every area. Any number of questions can read it while its instance
// changes it.
type Book struct {
	// shipped are the sets of an area without any of its own.
	shipped  *policy.Sets
	switches policy.Switches

	mu    sync.RWMutex
	pages map[wire.Area]page
	// version names the sets of all areas.
	version string
	// until is when the rules no longer count as current. Every meeting with the others moves it.
	until time.Time
	// behind is why the instance does not know which rules have changed.
	behind error
}

// page has the sets of one area, or why there are none.
type page struct {
	// made names the versions the sets come from.
	made    string
	sets    *policy.Sets
	failure error
}

// NewBook returns a book without any rules: InForce halts until an instance has filled it. Areas
// without sets of their own have the shipped rules.
func NewBook(shipped *policy.Sets, switches policy.Switches) *Book {
	return &Book{shipped: shipped, switches: switches, version: nameOf(shipped, nil)}
}

// InForce implements decision.Rules. The rules are those that apply at this moment.
func (b *Book) InForce(area wire.Area) (*policy.Combination, error) {
	if err := b.Current(); err != nil {
		return nil, fmt.Errorf("%w: %w", decision.ErrOutdated, err)
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	sets := b.shipped
	if found, own := b.pages[area]; own {
		if found.failure != nil {
			return nil, fmt.Errorf("%w: %w", decision.ErrOutdated, found.failure)
		}
		sets = found.sets
	}
	return sets.Apply(b.switches.On(area))
}

// Current returns why the instance must not decide anything, or nil. It is a condition for readiness.
func (b *Book) Current() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.behind != nil {
		return fmt.Errorf("the rules have changed, and the new ones are not here: %w", b.behind)
	}
	// Only its wall clock tells a machine that it has slept.
	if now := time.Now(); !now.Before(b.until) || !now.Round(0).Before(b.until.Round(0)) {
		return errors.New("the others may have changed the rules: no contact with the store for too long")
	}
	return nil
}

// Failures returns why areas have no rules, or nil. Questions in these areas halt, and the other areas
// go on, so it is a notice and not a condition for readiness.
func (b *Book) Failures() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var failures []error
	for _, area := range slices.Sorted(maps.Keys(b.pages)) {
		if failure := b.pages[area].failure; failure != nil {
			failures = append(failures, fmt.Errorf("area %s: %w", area, failure))
		}
	}
	return errors.Join(failures...)
}

// Version names the sets of all areas. It is equal on all instances that have the same ones, whatever
// they know about features.
func (b *Book) Version() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.version
}

// fill takes over the versions in force in all areas. An area whose versions are the same keeps its
// sets; one whose sets cannot be read has none. It returns the failures. Only the instance fills the
// book, so it can look into it without the lock.
func (b *Book) fill(
	versions []lifecycle.Version, read func(area []lifecycle.Version) (*policy.Sets, error),
) error {
	areas := map[wire.Area][]lifecycle.Version{}
	for _, version := range versions {
		areas[version.Area] = append(areas[version.Area], version)
	}
	pages := make(map[wire.Area]page, len(areas))
	for area, own := range areas {
		next := page{}
		for _, version := range own {
			next.made += fmt.Sprintf("%s %d %s\n", version.Set, version.Number, version.Hash)
		}
		if known := b.pages[area]; known.sets != nil && known.made == next.made {
			next = known
		} else {
			next.sets, next.failure = read(own)
		}
		pages[area] = next
	}
	b.mu.Lock()
	b.pages, b.version = pages, nameOf(b.shipped, pages)
	b.mu.Unlock()
	return b.Failures()
}

// confirm notes until when the rules in the book count as the current ones.
func (b *Book) confirm(until time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.until, b.behind = until, nil
}

// limit lets the rules count as current for a shorter time than was confirmed.
func (b *Book) limit(until time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if until.Before(b.until) {
		b.until = until
	}
}

// fallBehind stops all decisions: rules have changed, and the instance could not learn which.
func (b *Book) fallBehind(why error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.behind = why
}

// nameOf returns the name of the sets of all areas as 64 hexadecimal digits (Health.policy_version).
func nameOf(shipped *policy.Sets, pages map[wire.Area]page) string {
	text := shipped.Name
	for _, area := range slices.Sorted(maps.Keys(pages)) {
		text += "\n" + string(area)
		if sets := pages[area].sets; sets != nil {
			text += " " + sets.Name
		}
	}
	_, digits, _ := strings.Cut(string(wire.SHA256([]byte(text))), ":")
	return digits
}
