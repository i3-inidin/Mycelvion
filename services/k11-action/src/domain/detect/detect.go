// Package detect finds in the content of an action what rules ask about (K11 LLD 3.2, K20 LLD 3). It
// says how much it has found and in which form, never what: its result can be hashed, shown and kept.
package detect

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Content is what leaves with an action.
type Content struct {
	// Recipients are the addresses the action reaches, each once and in lower case.
	Recipients []string
	// Texts are the texts of the action in the order of its type.
	Texts []string
}

// Facts are what detectors say about a content (contract k11.rulebook.v1, Facts).
type Facts struct {
	Recipients   Recipients   `json:"recipients"`
	IBANs        IBANs        `json:"ibans"`
	Attachments  Attachments  `json:"attachments"`
	Amounts      Amounts      `json:"amounts"`
	PersonalData PersonalData `json:"personal_data"`
}

// Hash returns the hash by which the evidence chain names the facts.
func (f Facts) Hash() (wire.Hash, error) {
	text, err := wire.Canonical(f)
	if err != nil {
		return "", fmt.Errorf("write the facts for their hash: %w", err)
	}
	return wire.SHA256(text), nil
}

// Recipients says whom the action reaches.
type Recipients struct {
	Count int `json:"count"`
	// Internal counts those in a domain of the organisation.
	Internal int `json:"internal"`
	// ExternalDomains are the domains of the others, sorted and each once.
	ExternalDomains []string `json:"external_domains"`
}

// IBANs says how many different account numbers there are, and in which forms.
type IBANs struct {
	Count int      `json:"count"`
	Forms []string `json:"forms"`
}

// Attachments says how much is attached and of which kind. Nothing finds it yet: these are the facts of
// an action without attachments, and K11 has to refuse any other (LLD 10).
type Attachments struct {
	Count int      `json:"count"`
	Bytes int64    `json:"bytes"`
	Types []string `json:"types"`
	Signs []string `json:"signs"`
}

// Amounts says how many different amounts of money there are, and the largest in hundredths of its
// currency.
type Amounts struct {
	Count        int   `json:"count"`
	LargestCents int64 `json:"largest_cents"`
}

// PersonalData says how many different values there are that name or reach a person, and of which
// classes.
type PersonalData struct {
	Count   int      `json:"count"`
	Classes []string `json:"classes"`
}

// Detector finds the facts for one organisation.
type Detector struct {
	domains map[string]bool
}

// New returns a detector for the organisation with these mail domains, in lower case and ASCII form.
func New(domains []string) *Detector {
	own := make(map[string]bool, len(domains))
	for _, each := range domains {
		own[each] = true
	}
	return &Detector{domains: own}
}

// Facts searches a content. The texts are one text with ends of lines between them, because a reader
// puts together what stands half in the subject and half in the body. It is searched as it is and, if
// it has markup, as a reader sees it.
func (d *Detector) Facts(content Content) Facts {
	text := strings.Join(content.Texts, "\n")
	found := findings{values: map[string]map[string]bool{}, forms: map[string]bool{}, amounts: map[amount]bool{}}
	found.search(fold(text))
	if seen, ok := shown(text); ok {
		found.search(fold(seen))
	}
	return Facts{
		Recipients:   d.recipients(content.Recipients),
		IBANs:        IBANs{Count: len(found.values[classIBAN]), Forms: slices.Sorted(maps.Keys(found.forms))},
		Amounts:      Amounts{Count: len(found.amounts), LargestCents: found.largest},
		PersonalData: found.personalData(),
	}
}

// recipients tells the addresses of the organisation from others. A subdomain is internal only if it
// is one of the domains itself.
func (d *Detector) recipients(addresses []string) Recipients {
	found := Recipients{Count: len(addresses)}
	for _, address := range addresses {
		domain := address[strings.LastIndexByte(address, '@')+1:]
		if d.domains[domain] {
			found.Internal++
			continue
		}
		found.ExternalDomains = append(found.ExternalDomains, domain)
	}
	slices.Sort(found.ExternalDomains)
	found.ExternalDomains = slices.Compact(found.ExternalDomains)
	return found
}

// findings are the values that detectors have found, each once. They stay in this package.
type findings struct {
	// values are personal data by class, and forms the ways in which account numbers are written.
	values  map[string]map[string]bool
	forms   map[string]bool
	amounts map[amount]bool
	largest int64
}

// search adds what a folded text contains. The parts of an account number are neither an amount nor a
// telephone number, so what is found sign by sign is taken out first.
func (f *findings) search(text string) {
	var open []person
	for _, each := range written(text) {
		f.forms[each.form] = true
		open = append(open, each.person)
	}
	for _, each := range hidden(text, 0) {
		f.forms[each.form] = true
		f.add(each.person)
	}
	text = cut(text, open)
	for _, each := range slices.Concat(open, persons(text)) {
		f.add(each)
	}
	for _, each := range amounts(text) {
		f.amounts[each], f.largest = true, max(f.largest, each.hundredths)
	}
}

// add notes a value.
func (f *findings) add(found person) {
	if f.values[found.class] == nil {
		f.values[found.class] = map[string]bool{}
	}
	f.values[found.class][found.value] = true
}

// personalData returns the facts about everything that names or reaches a person.
func (f *findings) personalData() PersonalData {
	facts := PersonalData{Classes: slices.Sorted(maps.Keys(f.values))}
	for _, values := range f.values {
		facts.Count += len(values)
	}
	return facts
}
