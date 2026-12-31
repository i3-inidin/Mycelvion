// Package masking replaces personal data before a text goes to a provider, and puts it back into the
// answer (K10 LLD 4). What belongs to a placeholder is only in the memory of the call.
package masking

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Finding is a place in a text, in bytes, that needs protection.
type Finding struct {
	Start, End int
	// Kind says what stands there, in capital letters, e.g. PERSON. The placeholder shows it.
	Kind string
}

// Finder finds personal data.
type Finder interface {
	// Find returns the findings of every text, in the order of the texts. They can overlap.
	Find(ctx context.Context, texts []string) ([][]Finding, error)
}

var (
	// placeholder is the form of a placeholder that stands for one value.
	placeholder = regexp.MustCompile(`<([A-Z]{1,16})_([0-9]{1,9})>`)
	// beginning is what can become a placeholder with the next part of a text.
	beginning = regexp.MustCompile(`^<([A-Z]{0,16}|[A-Z]{1,16}_[0-9]{0,9})$`)

	errMisfit = errors.New("the findings do not fit the texts")
)

// value is something that needs protection, with its kind.
type value struct{ kind, text string }

// Mask has the placeholders of one call. The same value has the same one in all texts.
type Mask struct {
	masked map[string]string
	// numbered placeholders can be put back; the others say only what stood there.
	numbered bool
	last     map[string]int
	given    map[value]string
	values   map[string]string
}

// Of masks the texts of a call. Placeholders have numbers if somebody has to put the values back or to tell
// them apart. The numbers begin above those that the texts themselves have, so nobody can smuggle one in.
func Of(ctx context.Context, finder Finder, texts []string, numbered bool) (*Mask, error) {
	mask := &Mask{
		numbered: numbered, masked: map[string]string{}, last: map[string]int{}, given: map[value]string{},
		values: map[string]string{},
	}
	var different []string
	for _, text := range texts {
		if _, known := mask.masked[text]; known || strings.TrimSpace(text) == "" {
			continue
		}
		mask.masked[text], different = text, append(different, text)
		for _, match := range placeholder.FindAllStringSubmatch(text, -1) {
			number, _ := strconv.Atoi(match[2])
			mask.last[match[1]] = max(mask.last[match[1]], number)
		}
	}
	if len(different) == 0 {
		return mask, nil
	}
	found, err := finder.Find(ctx, different)
	if err != nil {
		return nil, err
	}
	if len(found) != len(different) {
		return nil, errMisfit
	}
	for index, text := range different {
		if mask.masked[text], err = mask.replace(text, found[index]); err != nil {
			return nil, err
		}
	}
	return mask, nil
}

// Text returns one of the texts without personal data.
func (m *Mask) Text(text string) string {
	if masked, known := m.masked[text]; known {
		return masked
	}
	return text
}

// replace puts placeholders in the place of the findings.
func (m *Mask) replace(text string, findings []Finding) (string, error) {
	var masked strings.Builder
	rest := 0
	for _, each := range united(findings) {
		if each.Start < 0 || each.End > len(text) || each.Start >= each.End {
			return "", errMisfit
		}
		masked.WriteString(text[rest:each.Start])
		masked.WriteString(m.placeholder(value{each.Kind, text[each.Start:each.End]}))
		rest = each.End
	}
	masked.WriteString(text[rest:])
	return masked.String(), nil
}

// united returns the findings in their order, with one for those that overlap. The longest of them says
// what it is.
func united(findings []Finding) []Finding {
	var together []Finding
	longest := 0
	for _, each := range slices.SortedFunc(slices.Values(findings), func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(b.End, a.End), cmp.Compare(a.Kind, b.Kind))
	}) {
		last := len(together) - 1
		if last < 0 || each.Start >= together[last].End {
			together, longest = append(together, each), each.End-each.Start
			continue
		}
		together[last].End = max(together[last].End, each.End)
		if length := each.End - each.Start; length > longest {
			together[last].Kind, longest = each.Kind, length
		}
	}
	return together
}

// placeholder returns the placeholder of a value.
func (m *Mask) placeholder(of value) string {
	if !m.numbered {
		return "<" + of.kind + ">"
	}
	given, known := m.given[of]
	if !known {
		m.last[of.kind]++
		given = "<" + of.kind + "_" + strconv.Itoa(m.last[of.kind]) + ">"
		m.given[of], m.values[given] = given, of.text
	}
	return given
}

// Restore puts the values back into a text. A placeholder that K10 has not given stays. Within the text of
// a JSON document a value has to be written as there.
func (m *Mask) Restore(text string, inJSON bool) string {
	return placeholder.ReplaceAllStringFunc(text, func(found string) string {
		value, given := m.values[found]
		switch {
		case !given:
			return found
		case inJSON:
			return quoted(value)
		}
		return value
	})
}

// quoted returns a value as it stands in a JSON document, without the marks around it. Values are parts
// of a request in JSON, so they can always be written.
func quoted(value string) string {
	text, _ := jsontext.AppendQuote(nil, value)
	return string(text[1 : len(text)-1])
}

// Stream puts the values back into a text that comes in parts.
type Stream struct {
	mask   *Mask
	inJSON bool
	held   string
}

// Stream returns a new one.
func (m *Mask) Stream(inJSON bool) *Stream { return &Stream{mask: m, inJSON: inJSON} }

// Take returns what can be said after the next part. It holds back an end that may be the beginning of a
// placeholder.
func (s *Stream) Take(part string) string {
	text := s.held + part
	end := len(text)
	if start := strings.LastIndexByte(text, '<'); start >= 0 && beginning.MatchString(text[start:]) {
		end = start
	}
	s.held = text[end:]
	return s.mask.Restore(text[:end], s.inJSON)
}

// Rest returns what is still held back when no further part comes.
func (s *Stream) Rest() string {
	rest := s.held
	s.held = ""
	return rest
}
