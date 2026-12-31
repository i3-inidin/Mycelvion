// Personal data in a text that can be told by its form (K20 LLD 3).

package detect

import (
	"regexp"
	"strings"
	"unicode"
)

// Classes of personal data (contract k11.rulebook.v1, Facts).
const (
	classEmail    = "email"
	classIBAN     = "iban"
	classNational = "national_id"
	classPhone    = "phone"
)

// fewestDigits is how many digits a telephone number has at least when others follow it.
const fewestDigits = 7

// phones are the forms of telephone numbers, the number in the first group.
var phones = []*regexp.Regexp{
	// with the code of a country
	regexp.MustCompile(`((?:\+|\b00) ?[1-9](?:[ ./()-]{0,3}\d){7,14})`),
	// with the zero before the area and a mark behind it
	regexp.MustCompile(`(?:^|[^\d.,:/-])(\(?0[1-9]\d{0,4}[ /()-]{1,3}\d(?:[ /-]?\d){4,9})`),
	// behind a word that says so
	regexp.MustCompile(`(?i)\b(?:tel|telefon|telephone|phone|mobil|mobile|handy|cell|fax)[ .-]{0,2}` +
		`(?:nr|no|nummer|number)?[ .:#]{0,3}([+(]?\d(?:[ ./()-]{0,3}\d){4,14})`),
}

// day is a date that looks like a telephone number.
var day = regexp.MustCompile(`^0\d[ /-][0-3]?\d[ /-](?:19|20)\d\d(?:\D|$)`)

// person is something in a text that names or reaches a person.
type person struct {
	class, value string
	place        [2]int
}

// persons returns the personal data of a folded text without account numbers. What is found is taken
// out before the next class is searched, so that one number is not two things.
func persons(text string) []person {
	var found []person
	for _, find := range []func(string) []person{mailboxes, nationals, telephones} {
		found = append(found, find(cut(text, found))...)
	}
	return found
}

// mailboxes finds the addresses of mailboxes, with letters of any alphabet.
func mailboxes(text string) []person {
	var found []person
	for last := 0; ; {
		at := strings.IndexByte(text[last:], '@')
		if at < 0 {
			return found
		}
		at += last
		box, domain := text[last:at], text[at+1:]
		box = strings.TrimLeft(box[len(strings.TrimRightFunc(box, inMailbox)):], "._%+-")
		domain = strings.TrimRight(domain[:len(domain)-len(strings.TrimLeftFunc(domain, inDomain))], ".-")
		if last = at + 1; box != "" && isDomain(domain) {
			last += len(domain)
			value := strings.ToLower(box + "@" + domain)
			found = append(found, person{classEmail, value, [2]int{at - len(box), last}})
		}
	}
}

func inMailbox(char rune) bool {
	return unicode.IsLetter(char) || unicode.IsNumber(char) || strings.ContainsRune("._%+-", char)
}

func inDomain(char rune) bool {
	return unicode.IsLetter(char) || unicode.IsNumber(char) || char == '.' || char == '-'
}

// isDomain reports whether a name has several parts and the last one begins with a letter, as every
// domain of the first level does.
func isDomain(name string) bool {
	last := strings.LastIndexByte(name, '.')
	return last > 0 && len(name)-last > 2 && strings.IndexFunc(name[last+1:], unicode.IsLetter) == 0
}

// telephones finds telephone numbers. The same number with and without the code of its country counts
// twice, because nobody knows from which country the text is.
func telephones(text string) []person {
	var found []person
	for _, form := range phones {
		text := cut(text, found)
		for _, place := range form.FindAllStringSubmatchIndex(text, -1) {
			start, end := place[2], place[3]
			number := text[start:end]
			if end < len(text) && isDigit(text[end]) {
				// Too many digits: the last group belongs to another number, or this is none.
				number = number[:max(0, strings.LastIndexAny(number, " ./()-"))]
				if len(onlyDigits(number)) < fewestDigits {
					continue
				}
			}
			if !day.MatchString(number) {
				found = append(found, person{classPhone, dialled(number), [2]int{start, start + len(number)}})
			}
		}
	}
	return found
}

// dialled returns a telephone number without marks and with one form of the international prefix.
func dialled(number string) string {
	digits := onlyDigits(strings.ReplaceAll(number, "(0)", ""))
	if rest, ok := strings.CutPrefix(digits, "00"); ok {
		return "+" + rest
	}
	if number[0] == '+' {
		return "+" + digits
	}
	return digits
}

// onlyDigits leaves out everything but the digits of a folded text.
func onlyDigits(text string) string {
	return strings.Map(func(char rune) rune {
		if char < '0' || char > '9' {
			return -1
		}
		return char
	}, text)
}

// cut returns a text with ends of lines in place of what has been found, so that nothing goes across it.
func cut(text string, found []person) string {
	if len(found) == 0 {
		return text
	}
	left := []byte(text)
	for _, each := range found {
		for at := each.place[0]; at < each.place[1]; at++ {
			left[at] = '\n'
		}
	}
	return string(left)
}
