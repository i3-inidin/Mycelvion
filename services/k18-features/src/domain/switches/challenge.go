// A prepared activation, and what a confirmation of it has to fulfil (K18 LLD part 2, 3 and 4.3).

package switches

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxRefusals is the number of refusals that end an activation.
const maxRefusals = 3

// Progress is how far an activation has come.
type Progress string

// The stages of an activation.
const (
	Open      Progress = "open"
	Waiting   Progress = "waiting_second"
	Confirmed Progress = "confirmed"
	Ended     Progress = "refused"
)

// Refusal is why a step of an activation does not count (field refusal of k18.feature).
type Refusal string

const (
	ended        Refusal = "expired"
	oldSignIn    Refusal = "sign_in_age"
	otherPerson  Refusal = "person"
	otherPhrase  Refusal = "phrase"
	otherWarning Refusal = "warning_hash"
)

// Challenge is a prepared activation as people see it. It is kept when it has ended, so that the hash
// of the warning in the evidence chain leads to the text that somebody was shown.
type Challenge struct {
	ID          wire.ID        `json:"id"`
	Feature     string         `json:"feature"`
	Areas       []wire.Area    `json:"areas"`
	Warning     string         `json:"warning"`
	WarningHash wire.Hash      `json:"warning_hash"`
	Phrase      string         `json:"phrase"`
	Expires     wire.Timestamp `json:"expires"`
	// SecondPerson says that a second person has to confirm. A change of the setting has no effect on
	// what is prepared already.
	SecondPerson     bool           `json:"second_person_required"`
	LastDeactivation []Record       `json:"last_deactivation,omitzero"`
	PreparedBy       wire.Pseudonym `json:"prepared_by"`
	// Reason and Jurisdictions come with the confirmation of the first person.
	Reason        string   `json:"reason,omitzero"`
	Jurisdictions []string `json:"jurisdictions,omitzero"`

	Progress Progress `json:"-"`
	Refusals int      `json:"-"`
	// KeptWarning and KeptReason are the texts as they are stored.
	KeptWarning Text `json:"-"`
	KeptReason  Text `json:"-"`
}

// isAbout reports whether the activation exists and is that of a feature.
func (c *Challenge) isAbout(feature string) bool { return c != nil && c.Feature == feature }

// objection returns why a confirmation of an activation that should have come so far does not count,
// or nothing.
func (c *Challenge) objection(given Confirmation, from Progress) Refusal {
	first := from == Open
	switch {
	case c.Progress != from || time.Now().After(c.Expires.Time):
		return ended
	case !given.By.fresh():
		return oldSignIn
	case (given.By.Person == c.PreparedBy) != first:
		return otherPerson
	case first && given.Phrase != c.Phrase:
		return otherPhrase
	case given.WarningHash != c.WarningHash:
		return otherWarning
	}
	return ""
}

// count counts a refusal. What has ended already stays as it is.
func (c *Challenge) count(why Refusal) {
	if why == ended {
		return
	}
	if c.Refusals++; c.Refusals >= maxRefusals {
		c.Progress = Ended
	}
}

// responsibility is the last paragraph of every warning (ADR-0028).
const responsibility = "The use of this feature may be restricted by law, depending on country, " +
	"jurisdiction and time. Mycelvion does not check that. The operator of this installation decides " +
	"whether to use the feature and is responsible for the decision. The legal points above are " +
	"information and no legal advice."

// warning returns the text that a person has to read before they switch a feature on.
func warning(feature Feature, areas []wire.Area, switchedOff []Record) string {
	var text strings.Builder
	line := func(format string, arguments ...any) { fmt.Fprintf(&text, format+"\n", arguments...) }
	line("You are about to switch on: %s (%s)", feature.Title, feature.ID)
	line("Areas: %s", list(areas))
	line("\nWithout the feature: %s", feature.EffectWhenOff)
	line("\nLegal points to consider:")
	for _, point := range feature.LegalPoints {
		line("- %s", point)
	}
	if len(switchedOff) > 0 {
		line("\nThe feature was switched off before:")
	}
	for _, record := range switchedOff {
		reason := record.Reason
		if reason == "" {
			reason = "K18 does not know the reason; its hash is in the evidence chain"
		}
		line("- %s, %s: %s", record.Area, record.Changed.UTC().Format("2 January 2006, 15:04 MST"), reason)
	}
	line("\n%s", responsibility)
	return text.String()
}

// list returns the names of areas for a text.
func list(areas []wire.Area) string {
	names := make([]string, len(areas))
	for index, area := range slices.Sorted(slices.Values(areas)) {
		names[index] = string(area)
	}
	return strings.Join(names, ", ")
}
