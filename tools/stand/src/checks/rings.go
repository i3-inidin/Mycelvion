// Rings, the keys of one person (K18 LLD 4.5 and 4.8), and the journal of the key service in the evidence
// chain (4.6).

package checks

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// attesting is the purpose of the keys with which K18 signs its certificates.
	attesting = "k18.journal"
	// destroying bounds how long a destruction may take. K18 goes on with one that did not work at once.
	destroying = time.Minute
	// takingOver bounds how long K13 may be without an entry of the journal: a section of it ends after a
	// minute (K18 LLD 4.6).
	takingOver = 3 * time.Minute
)

// ended lets K13 keep something about an external party and destroy the ring for it, as it does when the time
// is over. No legal hold can name an external party, but K18 asks K17 all the same.
func (c callers) ended(ctx context.Context) error {
	own, err := c.keyService(ctx, "k13", nil)
	if err != nil {
		return err
	}
	ring, kept, err := external(ctx, own)
	if err != nil {
		return err
	}
	if err := c.end(ctx, own, ring); err != nil {
		return err
	}
	if err := expected(kept.open(ctx, own), "k18.forbidden.destroyed"); err != nil {
		return fmt.Errorf("a ring that is destroyed: %w", err)
	}
	return nil
}

// external creates the ring of a new external party and seals something with it.
func external(ctx context.Context, own *keys.Service) (keys.Ring, sealed, error) {
	ring := keys.Ring{
		Purpose: "k13.person", Holder: wire.Pseudonym("x-" + strings.ToLower(rand.Text())),
		Year: time.Now().UTC().Year(), Retention: "short",
	}
	// Two entries about somebody new can come at the same time, so the second attempt is no fault.
	if err := errors.Join(own.CreateRing(ctx, ring), own.CreateRing(ctx, ring)); err != nil {
		return ring, sealed{}, fmt.Errorf("a ring for K13: %w", err)
	}
	kept, err := seal(ctx, own, ring.Purpose, ring.ID())
	if err == nil {
		err = kept.open(ctx, own)
	}
	if err != nil {
		err = fmt.Errorf("the ring of an external party: %w", err)
	}
	return ring, kept, err
}

// end orders the destruction of a ring and waits until its certificate proves it.
func (c callers) end(ctx context.Context, own *keys.Service, ring keys.Ring) error {
	order := keys.Destruction{Reason: "retention_end", Request: wire.NewID(), Checked: time.Now()}
	err := until(ctx, destroying, func() error {
		made, err := own.DestroyRing(ctx, ring, order)
		if err != nil {
			return err
		}
		return c.certified(ctx, own, made)
	})
	if err != nil {
		err = fmt.Errorf("the destruction of a ring: %w", err)
	}
	return err
}

// certified checks a certificate as somebody does years later: K18 has signed what it says, and the evidence
// chain has the destruction.
func (c callers) certified(ctx context.Context, by *keys.Service, made keys.Certificate) error {
	if made.State != keys.Executed {
		return fmt.Errorf("it is only %s", made.State)
	}
	if made.Evidence == (wire.EvidenceRef{}) {
		return errors.New("it does not name its place in the evidence chain yet")
	}
	var said map[string]jsontext.Value
	var proof struct {
		Signature jose.SignatureSet `json:"signature"`
	}
	text := []byte(made.Text)
	if err := errors.Join(json.Unmarshal(text, &said), json.Unmarshal(text, &proof)); err != nil {
		return err
	}
	for _, name := range []string{"state", "signature", "evidence"} {
		delete(said, name)
	}
	said["type"] = jsontext.Value(`"k18.destruction"`)
	statement, statementErr := wire.Canonical(said)
	published, publishedErr := by.KeySet(ctx, attesting)
	if err := errors.Join(statementErr, publishedErr); err != nil {
		return err
	}
	if _, err := proof.Signature.Verify(statement, jose.KeysOf(published, attesting)); err != nil {
		return fmt.Errorf("the signature of the certificate: %w", err)
	}
	entries, err := c.written(ctx, "k18.key.destroyed")
	if err != nil {
		return err
	}
	isIt := func(each entry) bool { return each.Fields["certificate"] == string(made.ID) }
	if !slices.ContainsFunc(entries, isIt) {
		return errors.New("the evidence chain does not have it")
	}
	fmt.Println("a ring is destroyed, with a certificate that K18 has signed and the evidence chain has")
	return nil
}

// written returns the entries of a type that K18 has written in the run of the check.
func (c callers) written(ctx context.Context, kind string) ([]entry, error) {
	calls, err := c.client(ctx, "k18", evidenceContract, nil)
	if err != nil {
		return nil, err
	}
	call, _ := callctx.From(ctx)
	entries, err := entriesOf(ctx, calls, call.Run)
	return slices.DeleteFunc(entries, func(each entry) bool { return each.Type != kind }), err
}

// personal lets K12 and K02 use the keys of somebody who is signed in. Nobody else opens anything with them,
// not even the same component for another person.
func (c callers) personal(ctx context.Context) error {
	who, whoErr := c.signIn(ctx, "staff-1")
	other, otherErr := c.signIn(ctx, "staff-2")
	if err := errors.Join(whoErr, otherErr); err != nil {
		return err
	}
	memory, memoryErr := c.keysFor(ctx, "k12", who)
	theirs, theirsErr := c.keysFor(ctx, "k12", other)
	orders, ordersErr := c.keysFor(ctx, "k02", who)
	if err := errors.Join(memoryErr, theirsErr, ordersErr); err != nil {
		return err
	}
	present, end := who.behind(ctx)
	defer end()
	instead, endOther := other.behind(ctx)
	defer endOther()
	ring := keys.Ring{Purpose: "k12.user", Holder: who.id}
	if err := memory.CreateRing(present, ring); err != nil {
		return fmt.Errorf("a ring for a person: %w", err)
	}
	// To encrypt something nobody has to be there.
	kept, err := seal(ctx, memory, ring.Purpose, ring.ID())
	if err != nil {
		return fmt.Errorf("the ring of a person: %w", err)
	}
	var faults []error
	for what, fault := range map[string]error{
		"the person opens it":    kept.open(present, memory),
		"nobody is there":        expected(kept.open(ctx, memory), notYours),
		"somebody else is there": expected(kept.open(instead, theirs), notYours),
		// This key needs a sign-in of the last five minutes (K18 LLD 4.3), which K02 states in its tokens.
		"a key for standing orders": orders.CreateRing(present, keys.Ring{Purpose: "k02.order", Holder: who.id}),
	} {
		if fault != nil {
			faults = append(faults, fmt.Errorf("the ring of a person, %s: %w", what, fault))
		}
	}
	return errors.Join(faults...)
}

// keysFor gives a component its keys, with the tokens of a person behind it.
func (c callers) keysFor(ctx context.Context, as string, who *person) (*keys.Service, error) {
	return c.keyService(ctx, as, (&relays{callers: c, who: who, made: map[string]*relay{}}).of(as))
}

// journalEntry is a place in the journal of an instance of K18, as its answers name it.
type journalEntry struct {
	Instance string `json:"instance"`
	Sequence int64  `json:"sequence"`
	// since is a time before the entry.
	since wire.Timestamp
}

// journaled uses a key and returns where the journal of K18 has that.
func (c callers) journaled(ctx context.Context) (journalEntry, error) {
	calls, err := c.client(ctx, "k02", keyContract, nil)
	if err != nil {
		return journalEntry{}, err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	var answer struct {
		Journal journalEntry `json:"journal"`
	}
	since := wire.Now()
	_, err = calls.Call(ctx, "wrap", client.Input{Body: map[string]string{"purpose": "k02.data"}}, &answer)
	answer.Journal.since = since
	return answer.Journal, err
}

// takenOver waits until the evidence chain has a section of the journal with an entry.
func (c callers) takenOver(ctx context.Context, used journalEntry) error {
	calls, err := c.client(ctx, "k18", evidenceContract, nil)
	if err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	return until(ctx, takingOver, func() error {
		var answer struct {
			Entries []struct {
				Fields struct {
					Instance string `json:"instance"`
					From     int64  `json:"from"`
					To       int64  `json:"to"`
				} `json:"fields"`
			} `json:"entries"`
		}
		_, err := calls.Call(ctx, "searchEntries", client.Input{Query: url.Values{
			"type": {"k18.journal.section"}, "from": {used.since.String()}, "limit": {"1000"},
		}}, &answer)
		if err != nil {
			return err
		}
		for _, each := range answer.Entries {
			part := each.Fields
			if part.Instance == used.Instance && part.From <= used.Sequence && used.Sequence <= part.To {
				fmt.Printf("the evidence chain has the entries %d to %d of the journal of K18\n", part.From, part.To)
				return nil
			}
		}
		return fmt.Errorf("no section of the journal in the evidence chain has the entry %d", used.Sequence)
	})
}
