// An evidence chain, a database and a key service in memory, for tests of the rules alone.

package secrets_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

var errLost = errors.New("the answer got lost")

// chain keeps every entry. When it is silent, nobody learns that it has taken one.
type chain struct {
	entries []secrets.Proven
	silent  bool
	// epoch counts the losses, and first is how many entries are of the epochs before.
	epoch, first int
	// meanwhile is what happens while somebody reads, after the last entry was found.
	meanwhile func()
}

// lose begins a new epoch: numbers begin again, while a reader still finds what was there before.
func (c *chain) lose() {
	c.first = len(c.entries)
	c.epoch++
}

// Write implements secrets.Chain. Everything that people do is done by dora.
func (c *chain) Write(_ context.Context, entry secrets.Entry) (wire.EvidenceRef, error) {
	place := wire.EvidenceRef{Sequence: uint64(len(c.entries[c.first:])) + 1}
	place.Hash = wire.SHA256(fmt.Appendf(nil, "%d/%s", c.epoch, place.Form()))
	added := secrets.Proven{Entry: entry, Time: wire.Now(), Evidence: place}
	if entry.ReasonHash != "" {
		added.Person = dora
	}
	c.entries = append(c.entries, added)
	if c.silent {
		return wire.EvidenceRef{}, errLost
	}
	return place, nil
}

// WriteAll implements secrets.Chain.
func (c *chain) WriteAll(ctx context.Context, entries []secrets.Entry) error {
	for _, entry := range entries {
		if _, err := c.Write(ctx, entry); err != nil {
			return err
		}
	}
	return nil
}

// Since implements secrets.Chain.
func (c *chain) Since(_ context.Context, since time.Time, take func(found secrets.Proven) error) error {
	for _, entry := range c.entries {
		if entry.Time.Before(since) {
			continue
		}
		if err := take(entry); err != nil {
			return err
		}
	}
	if c.meanwhile != nil {
		c.meanwhile()
	}
	return nil
}

// said returns what has happened to the secret, in short, e.g. "created 1".
func (c *chain) said() []string {
	var said []string
	for _, entry := range c.entries {
		text := fmt.Sprintf("%s %d", entry.Change, entry.Version)
		if entry.Refusal != "" {
			text = fmt.Sprintf("%s %s", entry.Change, entry.Refusal)
		}
		said = append(said, text)
	}
	return said
}

// store is a database whose changes are kept together or not at all.
type store struct {
	kept     map[secrets.Secret][]secrets.Version
	news     []secrets.News
	compared time.Time
	// failing lets every change fail at its very end.
	failing bool
}

// All implements secrets.Records.
func (s *store) All(_ context.Context, owner string) ([]secrets.Meta, error) {
	var found []secrets.Meta
	for secret, versions := range s.kept {
		if len(versions) > 0 && (owner == "" || secret.Owner == owner) {
			found = append(found, secrets.Describe(secret, slices.Clone(versions)))
		}
	}
	slices.SortFunc(found, func(a, b secrets.Meta) int { return cmp.Compare(a.ID(), b.ID()) })
	return found, nil
}

// Versions implements secrets.Records.
func (s *store) Versions(_ context.Context, secret secrets.Secret) ([]secrets.Version, error) {
	return slices.Clone(s.kept[secret]), nil
}

// Use implements secrets.Records.
func (s *store) Use(
	ctx context.Context, secret secrets.Secret, work func(living []secrets.Version) (int, error),
) error {
	return s.Change(ctx, secret, func(kept secrets.Book) error {
		versions := s.kept[secret]
		read, err := work(slices.DeleteFunc(slices.Clone(versions), func(one secrets.Version) bool {
			return one.State == secrets.Destroyed
		}))
		for _, version := range versions {
			if err == nil && version.Number == read {
				version.LastRead = wire.Now()
				err = kept.Keep(ctx, version)
			}
		}
		return err
	})
}

// Change implements secrets.Records.
func (s *store) Change(_ context.Context, secret secrets.Secret, work func(book secrets.Book) error) error {
	draft := &book{versions: slices.Clone(s.kept[secret])}
	if err := work(draft); err != nil {
		return err
	}
	if s.failing {
		return errLost
	}
	s.kept[secret] = draft.versions
	s.news = append(s.news, draft.news...)
	return nil
}

// Compared implements secrets.Agenda.
func (s *store) Compared(context.Context) (time.Time, error) { return s.compared, nil }

// Move implements secrets.Agenda.
func (s *store) Move(_ context.Context, to time.Time) error {
	s.compared = to
	return nil
}

// Over implements secrets.Agenda.
func (s *store) Over(_ context.Context, at time.Time) ([]secrets.Secret, error) {
	var found []secrets.Secret
	for secret, versions := range s.kept {
		if slices.ContainsFunc(versions, func(one secrets.Version) bool {
			return one.State == secrets.Overlap && !one.ReadableUntil.After(at)
		}) {
			found = append(found, secret)
		}
	}
	return found, nil
}

// Expiring implements secrets.Agenda.
func (s *store) Expiring(_ context.Context, before time.Time) ([]secrets.Expiry, error) {
	var found []secrets.Expiry
	for secret, versions := range s.kept {
		for _, one := range versions {
			if one.State == secrets.Current && !one.Expires.IsZero() && !one.Expires.After(before) {
				found = append(found, secrets.Expiry{Secret: secret, Version: one.Number, At: one.Expires.Time})
			}
		}
	}
	return found, nil
}

// book is one secret inside of one change.
type book struct {
	versions []secrets.Version
	news     []secrets.News
}

// Versions implements secrets.Book.
func (b *book) Versions(context.Context) ([]secrets.Version, error) {
	return slices.Clone(b.versions), nil
}

// Keep implements secrets.Book. Like the database it keeps no reason that is not sealed, never two current
// versions, and a value exactly as long as the version is not destroyed.
func (b *book) Keep(_ context.Context, version secrets.Version) error {
	version.Reason, version.DestructionReason = "", ""
	b.versions = slices.DeleteFunc(b.versions, func(one secrets.Version) bool { return one.Number == version.Number })
	if (version.State == secrets.Destroyed) != (version.Sealed == nil) {
		return fmt.Errorf("version %d is %s with the value %q", version.Number, version.State, version.Sealed)
	}
	if version.State == secrets.Current && slices.ContainsFunc(b.versions, func(one secrets.Version) bool {
		return one.State == secrets.Current
	}) {
		return errors.New("two current versions")
	}
	b.versions = append(b.versions, version)
	slices.SortFunc(b.versions, func(one, other secrets.Version) int { return cmp.Compare(other.Number, one.Number) })
	return nil
}

// Announce implements secrets.Book.
func (b *book) Announce(_ context.Context, news secrets.News) error {
	b.news = append(b.news, news)
	return nil
}

// seals writes the place in front of a text instead of sealing it, unless the keys are missing.
type seals struct{ missing bool }

// SealValue implements secrets.Seals.
func (s *seals) SealValue(_ context.Context, secret secrets.Secret, number int, value string) ([]byte, error) {
	return s.seal(fmt.Sprintf("%s/%d", secret.ID(), number), value)
}

// OpenValue implements secrets.Seals.
func (s *seals) OpenValue(_ context.Context, secret secrets.Secret, number int, sealed []byte) (string, error) {
	return s.open(fmt.Sprintf("%s/%d", secret.ID(), number), sealed)
}

// SealText implements secrets.Seals.
func (s *seals) SealText(_ context.Context, text string) (secrets.Text, error) {
	hash := wire.SHA256([]byte(text))
	sealed, err := s.seal(string(hash), text)
	return secrets.Text{Hash: hash, Sealed: sealed}, err
}

// OpenText implements secrets.Seals.
func (s *seals) OpenText(_ context.Context, text secrets.Text) (string, error) {
	if text.Sealed == nil {
		return "", nil
	}
	return s.open(string(text.Hash), text.Sealed)
}

func (s *seals) seal(place, text string) ([]byte, error) {
	if s.missing {
		return nil, errLost
	}
	return []byte(place + "|" + text), nil
}

func (s *seals) open(place string, sealed []byte) (string, error) {
	text, found := strings.CutPrefix(string(sealed), place+"|")
	if !found || s.missing {
		return "", errLost
	}
	return text, nil
}
