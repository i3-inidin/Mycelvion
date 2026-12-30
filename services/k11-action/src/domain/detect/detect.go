// Package detect finds in the content of an action what rules ask about (K11 LLD 3.2, K20 LLD 3). It
// says how much it has found and in which form, never what: its result can be hashed, shown and kept.
package detect

import (
	"maps"
	"slices"
	"strings"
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
	Recipients Recipients `json:"recipients"`
	IBANs      IBANs      `json:"ibans"`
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
	var found findings
	found.search(fold(text))
	if seen, ok := shown(text); ok {
		found.search(fold(seen))
	}
	return Facts{Recipients: d.recipients(content.Recipients), IBANs: found.accounts()}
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

// findings are the values that detectors have found. They stay in this package.
type findings struct {
	numbers, forms map[string]bool
}

// search adds what a folded text contains.
func (f *findings) search(text string) {
	if f.numbers == nil {
		f.numbers, f.forms = map[string]bool{}, map[string]bool{}
	}
	for _, each := range accounts(text, 0) {
		f.numbers[each.number], f.forms[each.form] = true, true
	}
}

// accounts returns the facts about account numbers.
func (f *findings) accounts() IBANs {
	return IBANs{Count: len(f.numbers), Forms: slices.Sorted(maps.Keys(f.forms))}
}
