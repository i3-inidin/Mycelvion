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
	// missed is why the last comparison with the evidence chain has no result.
	missed error
}

// page has the sets of one area, or why there are none.
type page struct {
	// made names the versions the sets come from.
	made    string
	sets    *policy.Sets
	failure error
	// overruled is what the versions say without any effect.
	overruled error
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

// Shipped implements decision.Rules. They are part of the program, so an instance always has them.
func (b *Book) Shipped() (*policy.Combination, error) {
	return b.shipped.Apply(nil)
}

// Current returns why the instance must not decide by the rules of areas, or nil. What only the shipped rules
// decide it still does. It is a condition for readiness, because that is nearly nothing.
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

// Uncompared returns why nobody knows whether the store still agrees with the evidence chain, or nil. The
// rules in the book are from the last time it did and go on, so it is a notice.
func (b *Book) Uncompared() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.missed == nil {
		return nil
	}
	return fmt.Errorf("the policy sets were not compared with the evidence chain: %w", b.missed)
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

// Overruled returns what the sets of areas say without any effect, because only the shipped rules decide about it,
// or nil. The other rules of these sets go on, so it is a notice.
func (b *Book) Overruled() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var idle []error
	for _, area := range slices.Sorted(maps.Keys(b.pages)) {
		if overruled := b.pages[area].overruled; overruled != nil {
			idle = append(idle, fmt.Errorf("area %s: %w", area, overruled))
		}
	}
	return errors.Join(idle...)
}

// Version names the sets of all areas. It is equal on all instances that have the same ones, whatever
// they know about features.
func (b *Book) Version() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.version
}

// fill takes over the versions in force in all areas. An area whose versions are the same keeps its
// sets; a disputed one has none, and nobody reads what the store has for it. It reports whether the sets
// of all others could be read, and whether it is certain that the disputed ones are wrong. Only the instance
// fills the book, so it can look into it without the lock.
func (b *Book) fill(
	versions []lifecycle.Version, disputed map[wire.Area]error,
	read func(area []lifecycle.Version) page,
) bool {
	areas := map[wire.Area][]lifecycle.Version{}
	for _, version := range versions {
		areas[version.Area] = append(areas[version.Area], version)
	}
	pages, isComplete := make(map[wire.Area]page, len(areas)), true
	for area, why := range disputed {
		pages[area] = page{failure: why}
		delete(areas, area)
		isComplete = isComplete && errors.Is(why, lifecycle.ErrUnproven)
	}
	for area, own := range areas {
		made := ""
		for _, version := range own {
			made += fmt.Sprintf("%s %d %s\n", version.Set, version.Number, version.Hash)
		}
		next := b.pages[area]
		if next.sets == nil || next.made != made {
			next = read(own)
			next.made = made
			isComplete = isComplete && next.failure == nil
		}
		pages[area] = next
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pages, b.version = pages, nameOf(b.shipped, pages)
	return isComplete
}

// miss notes why a comparison with the evidence chain has no result, or with nil that it has one.
func (b *Book) miss(why error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.missed = why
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
