// Tests of what goes into a proof package. The tests of the unit check a whole one with the keys of K18.

package proof

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	somebody wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	officer  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp45"
	// said is in every text that people have written.
	said = "the one with the blue bicycle"
)

var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// answers is an evidence chain that gives back what a test wants.
type answers struct {
	found Evidence
	err   error
}

// Prove implements Chain.
func (a answers) Prove(context.Context, []wire.EvidenceRef) (Evidence, error) { return a.found, a.err }

// place returns the place of the entry with a number.
func place(sequence uint64) wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: sequence, Hash: wire.SHA256([]byte(strconv.FormatUint(sequence, 10)))}
}

// finished returns a request about somebody with two entries, for which only the package is missing.
func finished(opener wire.Pseudonym) requests.Request {
	return requests.Request{
		ID: wire.NewID(), Kind: requests.Objection, Subject: somebody, Opener: opener, Area: "default",
		Note: said, Opened: noon, Due: noon.AddDate(0, 1, 0), Told: true,
		Evidence: place(3), Entries: []wire.EvidenceRef{place(3), place(4)},
		Parts: []requests.Part{{
			Component: "k12", Round: 1, State: requests.PartState(requests.NothingHeld), Confirmed: noon,
			Evidence: place(4), Said: requests.Confirmation{Result: requests.NothingHeld, Round: 1, Note: said},
		}},
	}
}

// maker makes packages with the evidence that a test wants.
func maker(t *testing.T, chain answers) Maker {
	return Maker{Chain: chain, Keys: checkpointtest.New(t, "1"), Installation: "test"}
}

// K13 withholds the personal part of an entry, and only the opening for somebody else has one. Everything
// else has to lead to its leaf.
func TestWhatK13MayWithhold(t *testing.T) {
	for what, each := range map[string]struct {
		opener   wire.Pseudonym
		withheld uint64
		wanted   error
	}{
		"nothing":                       {somebody, 0, nil},
		"the opening for somebody else": {officer, 3, nil},
		"the opening for oneself":       {somebody, 3, ErrAltered},
		"another entry":                 {officer, 4, ErrAltered},
	} {
		request := finished(each.opener)
		var found Evidence
		for _, entry := range request.Entries {
			found.Entries = append(found.Entries, Entry{
				EvidenceRef: entry, Text: []byte("{}"), Withheld: entry.Sequence == each.withheld,
			})
		}
		made, err := maker(t, answers{found: found}).Make(t.Context(), request, noon)
		if !errors.Is(err, each.wanted) || (err == nil) != (len(made.Archive) > 0) {
			t.Errorf("K13 withholds %s: %v, %d bytes", what, err, len(made.Archive))
		}
	}
	_, err := maker(t, answers{err: ErrEarly}).Make(t.Context(), finished(somebody), noon)
	if !errors.Is(err, ErrEarly) {
		t.Errorf("without a checkpoint: %v", err)
	}
}

// The package says what was done and what it cannot prove. It has nobody's words, and it does not name the
// objects of others.
func TestWhatThePackageSays(t *testing.T) {
	object, certificate := wire.NewID(), wire.NewID()
	request := finished(somebody)
	request.Kind, request.Parts[0].Said.Objects = requests.Erasure, []wire.ID{object}
	request.Decisions = []requests.Decision{{
		Verdict: requests.Settle, Holder: "k09", Erase: []wire.ID{object}, Justification: said, At: noon,
	}}
	request.Keys = []requests.Key{{
		Ring: requests.Ring{Purpose: "k12.user"}, State: requests.KeyExecuted,
		Certificate: requests.Certificate{ID: certificate, Text: `{"id":"` + string(certificate) + `"}`},
	}}
	day, err := wire.ParseDuration("P1D")
	if err != nil {
		t.Fatal(err)
	}
	made := maker(t, answers{})
	made.NotAsked = []holders.Unasked{{Component: "k19", Holds: "tokens", Reason: "they end", EndsAfter: day}}
	files, err := made.files(request, Evidence{Earlier: []wire.EvidenceRef{place(3)}}, noon)
	if err != nil || len(files) != 3 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, each := range files {
		if text := string(each.text); strings.Contains(text, said) || strings.Contains(text, string(object)) {
			t.Errorf("%s says too much: %s", each.name, text)
		}
	}
	if text := string(files[1].text); text != "[\n"+request.Keys[0].Certificate.Text+"\n]\n" {
		t.Errorf("the certificates are %s", text)
	}
	var members map[string]any
	if err := json.Unmarshal(files[0].text, &members); err != nil {
		t.Fatal(err)
	}
	wanted := []string{
		"after_restore", "area", "decisions", "delayed", "due", "evidence", "holders", "id", "keys", "kind",
		"not_asked", "on_behalf", "opened", "subject", "without_proof",
	}
	if found := slices.Sorted(maps.Keys(members)); !slices.Equal(found, wanted) {
		t.Errorf("the request has %q", found)
	}
	if text := string(files[0].text); !strings.Contains(text, `"ends_after": "P1D"`) {
		t.Errorf("who is not asked: %s", text)
	}
	if text := made.describe(finished(somebody), nil, noon).AfterRestore; text != "" {
		t.Errorf("a request that erases nothing says what becomes of an erasure after a restore: %s", text)
	}
}
