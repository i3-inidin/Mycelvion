// Tests that the database gives back what it was told to keep, and who has to wait for whom.

package postgres_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

var (
	models = secrets.Secret{Owner: "k10-adapter", Name: "models"}
	mail   = secrets.Secret{Owner: "k01-front", Name: "mail"}
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// events keeps what was announced.
type events []secrets.News

// Announce implements postgres.Announcer.
func (e *events) Announce(_ context.Context, _ pgx.Tx, news secrets.News) error {
	*e = append(*e, news)
	return nil
}

// open returns an empty database.
func open(t *testing.T) (*postgres.Records, *events) {
	t.Helper()
	announced := &events{}
	return postgres.New(storetest.Open(t, servicetest.New(t), os.DirFS("migrations")), announced), announced
}

// written returns a text as it is stored.
func written(text string) secrets.Text {
	return secrets.Text{Hash: wire.SHA256([]byte(text)), Sealed: []byte(`{"sealed": "` + text + `"}`)}
}

// version returns a version that has a value. The hash of its entry in the evidence chain follows from its
// number. The place is the same for all, as it can be in different epochs of the chain.
func version(number uint8, until time.Time) secrets.Version {
	made := secrets.Version{
		Number: int(number), Created: wire.Now(), CreatedBy: "p-01h2xcejqtf2nbrexx3vqjhp41", State: secrets.Current,
		Evidence: wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte{number})},
		Kind:     "token", Sealed: []byte(`{"sealed": "a value"}`), Why: written("a reason"),
	}
	if !until.IsZero() {
		made.State, made.ReadableUntil = secrets.Overlap, wire.At(until)
	}
	return made
}

// change keeps versions as one change.
func change(t *testing.T, kept *postgres.Records, secret secrets.Secret, versions ...secrets.Version) error {
	t.Helper()
	return kept.Change(t.Context(), secret, func(book secrets.Book) error {
		for _, one := range versions {
			if err := book.Keep(t.Context(), one); err != nil {
				return err
			}
			if err := book.Announce(t.Context(), secrets.News{Secret: secret, Version: one.Number}); err != nil {
				return err
			}
		}
		return nil
	})
}

// keep keeps versions and fails the test when that does not succeed.
func keep(t *testing.T, kept *postgres.Records, secret secrets.Secret, versions ...secrets.Version) {
	t.Helper()
	if err := change(t, kept, secret, versions...); err != nil {
		t.Fatal(err)
	}
}

// expect fails the test unless a secret has exactly these versions.
func expect(t *testing.T, kept *postgres.Records, secret secrets.Secret, versions ...secrets.Version) {
	t.Helper()
	found, err := kept.Versions(t.Context(), secret)
	if err != nil || len(found)+len(versions) > 0 && !reflect.DeepEqual(found, versions) {
		t.Errorf("found    %+v, %v\nexpected %+v", found, err, versions)
	}
}

func TestAVersionIsKeptAsItIs(t *testing.T) {
	kept, announced := open(t)
	first, second := version(1, time.Now().Add(time.Hour)), version(2, time.Time{})
	second.Expires = wire.At(time.Now().AddDate(1, 0, 0))
	keep(t, kept, models, first, second)
	expect(t, kept, models, second, first)
	expect(t, kept, mail)

	first.State, first.Destroyed, first.Sealed = secrets.Destroyed, wire.Now(), nil
	first.DestroyedBy, first.WhyDestroyed = "p-01h2xcejqtf2nbrexx3vqjhp42", written("another reason")
	second.State, second.ReadableUntil = secrets.Overlap, wire.Now()
	third := version(3, time.Time{})
	keep(t, kept, models, first, second, third)
	expect(t, kept, models, third, second, first)
	if len(*announced) != 5 {
		t.Errorf("%d events", len(*announced))
	}
}

func TestAListHasNeitherValuesNorReasons(t *testing.T) {
	kept, _ := open(t)
	first, second, other := version(1, time.Now()), version(2, time.Time{}), version(3, time.Time{})
	keep(t, kept, models, first, second)
	keep(t, kept, mail, other)
	for _, one := range []*secrets.Version{&first, &second, &other} {
		one.Sealed, one.Why.Sealed = nil, nil
	}
	ofModels := secrets.Describe(models, []secrets.Version{second, first})
	ofMail := secrets.Describe(mail, []secrets.Version{other})
	for owner, expected := range map[string][]secrets.Meta{
		"": {ofMail, ofModels}, models.Owner: {ofModels}, "k11-adapter-files": nil,
	} {
		if found, err := kept.All(t.Context(), owner); err != nil || !reflect.DeepEqual(found, expected) {
			t.Errorf("secrets of %q: %+v, %v\nexpected %+v", owner, found, err, expected)
		}
	}
}

func TestAChangeThatFailsLeavesNothing(t *testing.T) {
	kept, _ := open(t)
	first := version(1, time.Time{})
	keep(t, kept, models, first)
	ended := first
	ended.State, ended.ReadableUntil = secrets.Overlap, wire.Now()
	if err := change(t, kept, models, ended, version(2, time.Time{}), version(3, time.Time{})); err == nil {
		t.Error("a secret has two current versions")
	}
	expect(t, kept, models, first)
}

func TestOnlyWhatSomebodyGotCountsAsRead(t *testing.T) {
	kept, _ := open(t)
	gone := version(2, time.Now())
	gone.State, gone.Destroyed, gone.Sealed = secrets.Destroyed, wire.Now(), nil
	keep(t, kept, models, version(1, time.Now().Add(time.Hour)), gone, version(3, time.Time{}))
	lost := errors.New("nobody got it")
	for _, outcome := range []error{lost, nil} {
		err := kept.Use(t.Context(), models, func(living []secrets.Version) (int, error) {
			if len(living) != 2 || living[0].Number != 3 || living[1].Number != 1 {
				t.Errorf("versions with a value: %+v", living)
			}
			return 1, outcome
		})
		found, _ := kept.Versions(t.Context(), models)
		if !errors.Is(err, outcome) || found[2].LastRead.IsZero() != (outcome != nil) || !found[0].LastRead.IsZero() {
			t.Errorf("after %v: %v, %+v", outcome, err, found)
		}
	}
}

func TestAChangeWaitsForThoseWhoRead(t *testing.T) {
	kept, _ := open(t)
	keep(t, kept, models, version(1, time.Time{}))
	read := func([]secrets.Version) (int, error) { return 1, nil }
	changed := make(chan error, 1)
	err := kept.Use(t.Context(), models, func([]secrets.Version) (int, error) {
		if err := kept.Use(t.Context(), models, read); err != nil {
			t.Errorf("two cannot read at the same time: %v", err)
		}
		if err := change(t, kept, mail, version(2, time.Time{})); err != nil {
			t.Errorf("another secret cannot change: %v", err)
		}
		go func() {
			changed <- kept.Change(t.Context(), models, func(secrets.Book) error { return nil })
			close(changed)
		}()
		select {
		case err := <-changed:
			t.Errorf("the secret changes while somebody reads it: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		return 1, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-changed; err != nil {
		t.Error(err)
	}
}

func TestWhatThereIsToDo(t *testing.T) {
	kept, _ := open(t)
	now := time.Now().Truncate(time.Millisecond)
	if compared, err := kept.Compared(t.Context()); err != nil || !compared.Equal(time.Unix(0, 0)) {
		t.Errorf("before the first comparison: %s, %v", compared, err)
	}
	for _, to := range []time.Time{now, now.Add(-time.Hour)} {
		if err := kept.Move(t.Context(), to); err != nil {
			t.Fatal(err)
		}
	}
	if compared, err := kept.Compared(t.Context()); err != nil || !compared.Equal(now) {
		t.Errorf("compared until %s instead of %s, %v", compared, now, err)
	}

	soon, late := version(2, time.Time{}), version(4, time.Time{})
	soon.Expires, late.Expires = wire.At(now.Add(time.Hour)), wire.At(now.Add(3*time.Hour))
	keep(t, kept, models, version(1, now), soon)
	keep(t, kept, mail, version(3, now.Add(time.Hour)), late, version(5, now.Add(time.Hour)))
	over, err := kept.Over(t.Context(), now)
	if err != nil || !reflect.DeepEqual(over, []secrets.Secret{models}) {
		t.Errorf("overlaps that are over: %+v, %v", over, err)
	}
	expiring, err := kept.Expiring(t.Context(), now.Add(2*time.Hour))
	if err != nil || len(expiring) != 1 || expiring[0].Secret != models || expiring[0].Version != 2 ||
		!expiring[0].At.Equal(soon.Expires.Time) {
		t.Errorf("expiring: %+v, %v", expiring, err)
	}
}
