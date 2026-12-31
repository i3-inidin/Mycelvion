// One comparison: read everything, judge it, and only then change something.

package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	// pace is after how many corrections a comparison waits until they are in the evidence chain. A
	// sign-in waits for the entries of earlier changes; after thousands of them it would give up.
	pace = 100
	// named is how many missing groups a notice names.
	named = 5
)

// The reasons why a comparison leaves somebody as they are.
const (
	silent   = "the IDM does not say whether they may still sign in there"
	unusable = "what the IDM says about them cannot be used"
	hidden   = "the IDM has them, but not in its listing"
	unclear  = "the IDM does not say whether it still has them"
)

// The reasons not to believe a listing. A wrong setting, here or at the IDM, would otherwise take the
// platform from everybody.
var (
	errNobody = errors.New("the listing of the IDM names nobody; K02 may have no right to see people there")
	errOthers = errors.New("the listing of the IDM has other identifiers than its sign-ins; " +
		"see subject_attribute in the configuration")
	errSilence = errors.New("the IDM does not say who is there")
	errTooLong = errors.New("a comparison takes longer than the time until the next one")
)

// comparison is one comparison on its way.
type comparison struct {
	*Reconciler
	listing directory.Listing
	// known has the people of the IDM who have not left, with who has brought them; listed has the
	// subjects of the listing.
	known  map[string]directory.Source
	listed map[string]bool
	// missing are the groups of the configuration that the IDM does not have.
	missing     []string
	corrections int
	// left counts by the reason the people who stay as they are, and doubt is why the IDM did not say
	// whether it still has the first of them.
	left  map[string]int
	doubt error
	// unnamed counts the people whose names could not be compared, because the key of the names is halted.
	unnamed int
}

// newComparison returns a comparison that has not begun.
func newComparison(own *Reconciler) *comparison {
	return &comparison{Reconciler: own, listed: map[string]bool{}, left: map[string]int{}}
}

// run makes the comparison.
func (c *comparison) run(ctx context.Context) Result {
	err := c.steps(ctx)
	result := Result{
		Outcome: Complete, Corrections: c.corrections, MissingGroup: len(c.missing) > 0, Notice: c.notice(),
	}
	switch {
	case errors.Is(err, errSilence):
		result.Outcome = Unreachable
	case err != nil || len(c.left) > 0 || c.unnamed > 0:
		result.Outcome = Partial
	}
	if err != nil && ctx.Err() != nil {
		err = errTooLong
	}
	if err != nil {
		result.Failed, result.Notice = true, err.Error()
	}
	return result
}

// steps reads what K02 knows and then what the IDM lists, in this order: whoever was known before has to
// be in a listing that is made later. People who have left lose the platform first.
func (c *comparison) steps(ctx context.Context) (err error) {
	issuer := c.connection.Issuer
	if c.known, c.listing.Began, err = c.ledger.Present(ctx, issuer); err != nil {
		return err
	}
	entries, err := c.idm.People(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errSilence, err)
	}
	// An account without an identifier can neither sign in nor be known here.
	entries = slices.DeleteFunc(entries, func(entry Entry) bool { return entry.Subject == "" })
	for _, entry := range entries {
		c.listed[entry.Subject] = true
	}
	if err := c.believe(ctx, entries); err != nil {
		return err
	}
	if err := c.checkGroups(ctx, entries); err != nil {
		return err
	}
	if err := c.dismiss(ctx); err != nil {
		return err
	}
	return c.follow(ctx, entries)
}

// believe returns why the listing cannot be true: nobody is in it, or it has somebody with the user name
// of a person who is known under another identifier.
func (c *comparison) believe(ctx context.Context, entries []Entry) error {
	if len(entries) == 0 {
		return errNobody
	}
	absent := c.absent()
	if len(absent) == 0 {
		return nil
	}
	for _, entry := range entries {
		namesakes, err := c.directory.ByUser(ctx, c.connection.Issuer, entry.Names.User)
		if err != nil {
			return err
		}
		for _, person := range namesakes {
			if _, listedOtherwise := absent[person.Subject.ID]; listedOtherwise {
				return errOthers
			}
		}
	}
	return nil
}

// absent returns the people who show whether a listing has the identifiers of the sign-ins and of SCIM:
// those whom no listing has brought yet or, if there are none, everybody. One of them in the listing is
// enough to show it; then it returns nobody.
func (c *comparison) absent() map[string]directory.Source {
	found := maps.Clone(c.known)
	maps.DeleteFunc(found, func(_ string, source directory.Source) bool { return source == directory.Reconcile })
	if len(found) == 0 {
		found = c.known
	}
	for subject := range found {
		if c.listed[subject] {
			return nil
		}
	}
	return found
}

// checkGroups finds the groups of the configuration that the IDM does not have. Their members keep for a
// while what the group gives them, because somebody may have deleted it by mistake.
func (c *comparison) checkGroups(ctx context.Context, entries []Entry) error {
	there := map[string]bool{}
	for _, entry := range entries {
		for _, group := range entry.Groups {
			there[group] = true
		}
	}
	for _, group := range c.directory.Mapped(c.connection.Issuer) {
		found := there[group]
		if !found {
			var err error
			if found, err = c.idm.HasGroup(ctx, group); err != nil {
				return fmt.Errorf("%w: %w", errSilence, err)
			}
		}
		if !found {
			c.missing = append(c.missing, group)
		}
	}
	held, err := c.ledger.Missing(ctx, c.connection.Issuer, c.missing, Grace)
	c.listing.Held = map[string]bool{}
	for _, group := range held {
		c.listing.Held[group] = true
	}
	return err
}

// dismiss takes the platform from everybody who has left. A listing in pages can lose somebody when
// others are deleted meanwhile, so the IDM has to say once more that somebody is gone.
func (c *comparison) dismiss(ctx context.Context) error {
	for _, subject := range slices.Sorted(maps.Keys(c.known)) {
		if c.listed[subject] {
			continue
		}
		there, err := c.idm.HasPerson(ctx, subject)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			if c.left[unclear]++; c.doubt == nil {
				c.doubt = err
			}
		case there:
			c.left[hidden]++
		default:
			changed, err := c.directory.Dismiss(ctx, directory.Subject{Issuer: c.connection.Issuer, ID: subject})
			if err != nil {
				return err
			}
			c.count(ctx, changed)
		}
	}
	return nil
}

// follow brings everybody in the listing up to date.
func (c *comparison) follow(ctx context.Context, entries []Entry) error {
	for _, entry := range entries {
		if entry.Active == nil {
			if _, here := c.known[entry.Subject]; here {
				c.left[silent]++
			}
			continue
		}
		changed, err := c.directory.Follow(ctx, directory.Observation{
			Subject: directory.Subject{Issuer: c.connection.Issuer, ID: entry.Subject},
			Active:  *entry.Active, Names: entry.Names, Groups: entry.Groups,
		}, c.listing)
		switch {
		case errors.Is(err, directory.ErrUnusable):
			c.left[unusable]++
			continue
		case errors.Is(err, directory.ErrNamesHalted):
			c.unnamed++
		case err != nil:
			return err
		}
		c.count(ctx, changed)
	}
	return nil
}

// count counts a correction.
func (c *comparison) count(ctx context.Context, changed bool) {
	if !changed {
		return
	}
	if c.corrections++; c.corrections%pace == 0 {
		c.ledger.Settle(ctx)
	}
}

// notice returns what an administrator has to know about a comparison that did not fail.
func (c *comparison) notice() string {
	var texts []string
	if count := len(c.missing); count > 0 {
		texts = append(texts, fmt.Sprintf("groups of the configuration that the IDM does not have: %d, among them %s",
			count, strings.Join(c.missing[:min(named, count)], ", ")))
	}
	for _, reason := range slices.Sorted(maps.Keys(c.left)) {
		texts = append(texts, fmt.Sprintf("people not compared, because %s: %d", reason, c.left[reason]))
	}
	if c.unnamed > 0 {
		texts = append(texts, fmt.Sprintf("names not updated and new people not taken in, because the key k02.data is "+
			"halted: %d; everything else about them counts already", c.unnamed))
	}
	if c.doubt != nil {
		texts = append(texts, fmt.Sprintf("asked for one person: %v", c.doubt))
	}
	return strings.Join(texts, "; ")
}
