// Entries that say something about people: their keys come from K18, which can be slow or away.

package chain_test

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// ring is the ring of the person in these tests, without the year and the class.
const ring = "k13.person/p-00000000000000000000000001/"

// about returns an entry that says something about a person.
func about(key, approver string) intake.Draft {
	made := draft(key, "confirmed")
	made.Retention = "standard"
	made.Persons = []intake.Person{{
		Pseudonym: "p-00000000000000000000000001", Fields: jsontext.Value(fmt.Sprintf(`{"approver":%q}`, approver)),
	}}
	return made
}

func TestWhatIsSaidAboutPeopleIsNeverStoredInPlaintext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		places := write(t, running, draft("1", "a"), about("2", "Erika Mustermann"))
		found, err := running.Entry(t.Context(), 1, places[1].Sequence)
		if parts := found.Entry.PersonalParts; err != nil || len(parts) != 1 || parts[0].Ring != ring+"2000/standard" {
			t.Fatalf("entry %+v, %v", found.Entry, err)
		}
		for _, stored := range [][]byte{over.log[1], over.contents[1]} {
			if len(stored) == 0 || bytes.Contains(stored, []byte("Mustermann")) {
				t.Errorf("stored: %s", stored)
			}
		}
		if err := over.broken(); err != nil {
			t.Error(err)
		}
	})
}

func TestARepeatSaysTheSameAboutPeople(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, stop := start(t, newState(1))
		defer stop()
		first := write(t, running, about("1", "Erika Mustermann"))
		again := write(t, running, about("1", "Erika Mustermann"), about("2", "a"), about("2", "a"))
		if again[0] != first[0] || again[1] != again[2] || again[1].Sequence != 1 {
			t.Errorf("first %v, again %v", first, again)
		}
		for _, batch := range [][]intake.Draft{
			{draft("3", "c"), about("1", "Max Mustermann")},
			{draft("3", "c"), about("4", "a"), about("4", "b")},
			{draft("3", "c"), draft("1", "confirmed")},
		} {
			if _, err := running.Write(t.Context(), batch); !errors.Is(err, chain.ErrConflict) {
				t.Errorf("error %v", err)
			}
		}
		if size := running.Head().Size; size != 2 {
			t.Errorf("%d entries", size)
		}
	})
}

func TestNobodyWaitsForTheKeysOfOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		over.people.Answer(time.Minute, nil)
		slow := make(chan error, 1)
		go func() {
			_, err := running.Write(t.Context(), []intake.Draft{about("1", "a")})
			slow <- err
		}()
		synctest.Wait()
		began := time.Now()
		write(t, running, draft("2", "b"))
		if waited := time.Since(began); waited != 0 {
			t.Errorf("another entry waited for %v", waited)
		}
		if err := <-slow; err != nil {
			t.Error(err)
		}
	})
}

func TestWithoutKeysOnlyEntriesAboutPeopleFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, about("1", "a"))
		away := errors.New("K18 does not answer")
		over.people.Answer(0, away)
		for _, batch := range [][]intake.Draft{{draft("2", "b"), about("3", "c")}, {about("1", "a")}} {
			if _, err := running.Write(t.Context(), batch); !errors.Is(err, away) {
				t.Errorf("error %v", err)
			}
		}
		if halt, _ := running.Halted(); halt != nil {
			t.Errorf("the chain halts: %v", halt)
		}
		if place := write(t, running, draft("2", "b")); place[0].Sequence != 1 {
			t.Errorf("place %v", place)
		}
	})
}

// The clock of a test begins with the year 2000.
func TestAPartIsUnderTheRingOfTheYearInWhichItIsStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The year passes before the chain runs, which looks after its stores every few seconds.
		time.Sleep(time.Until(time.Date(2000, time.December, 31, 23, 59, 59, 0, time.UTC)))
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		over.people.Answer(2*time.Second, nil)
		place := write(t, running, about("1", "a"))
		found, err := running.Entry(t.Context(), 1, place[0].Sequence)
		if err != nil || found.Entry.Time.Year() != 2001 || found.Entry.PersonalParts[0].Ring != ring+"2001/standard" {
			t.Errorf("entry %+v, %v", found.Entry, err)
		}
		asked := over.people.Rings()
		if !slices.Equal(asked, []string{ring + "2000/standard", ring + "2001/standard"}) {
			t.Errorf("asked for %v", asked)
		}
	})
}

func TestAnEntryThatGetsTooLargeWithItsPartsIsRefusedAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, stop := start(t, newState(1))
		defer stop()
		long := about("1", strings.Repeat("a", entry.MaxSize))
		_, err := running.Write(t.Context(), []intake.Draft{draft("2", "b"), long})
		if !errors.Is(err, entry.ErrTooLarge) {
			t.Errorf("error %v", err)
		}
		if place := write(t, running, draft("2", "b")); place[0].Sequence != 0 {
			t.Errorf("place %v", place)
		}
	})
}
