// The form of a text in which it is searched, and how a number is read from it.

package detect

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// gap is what stands between two signs of a text.
type gap uint8

const (
	// joined: nothing.
	joined gap = iota
	// separated: blanks, punctuation or other marks.
	separated
	// broken: the end of a line, perhaps with other marks.
	broken
	// apart: something that ends a number.
	apart
)

// widestGap is how many marks may stand between two signs of one number.
const widestGap = 8

// spelledZero to spelledNine are how a digit is noted that the text has as a word. A folded text never
// contains them, because folding makes plain digits of them.
const (
	spelledZero = '\uff10'
	spelledNine = '\uff19'
)

// fold brings a text into the form in which it is searched: letters and digits in another shape, such
// as full-width ones, become plain, accents and marks nobody sees go away.
func fold(text string) string {
	if plain(text) {
		return text
	}
	var folded strings.Builder
	folded.Grow(len(text))
	for _, char := range norm.NFKD.String(text) {
		switch digit, isNumber := digitOf(char); {
		case unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf):
		case isNumber:
			folded.WriteByte(digit)
		default:
			folded.WriteRune(char)
		}
	}
	return folded.String()
}

// plain reports whether a text is ASCII only, which is searched as it is.
func plain(text string) bool {
	for place := range len(text) {
		if text[place] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// plainDigits are the digits by their value.
const plainDigits = "0123456789"

// digitOf returns the plain form of a decimal digit of any script. Unicode has the ten digits of a
// script in a row that begins with zero; before it can only stand another row of ten.
func digitOf(char rune) (byte, bool) {
	if !unicode.IsDigit(char) {
		return 0, false
	}
	value := 0
	for unicode.IsDigit(char - 1) {
		char, value = char-1, value+1
	}
	return plainDigits[value%10], true
}

// sign is a letter or a digit in its plain form, A to Z or 0 to 9.
type sign struct {
	char   byte
	before gap
	// spelled says that the text has the digit as a word.
	spelled bool
}

// fits reports whether a sign belongs to a class of an account number: digits (n), letters (a) or
// either (c).
func (s sign) fits(class byte) bool {
	switch class {
	case 'n':
		return isDigit(s.char)
	case 'a':
		return isLetter(s.char)
	}
	return true
}

func isDigit(char byte) bool { return char >= '0' && char <= '9' }

func isLetter(char byte) bool { return char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' }

// capital returns a plain letter as a capital, and a digit as it is.
func capital(char byte) byte {
	if char >= 'a' {
		return char - 'a' + 'A'
	}
	return char
}

// reader reads the letters and digits of a folded text one after the other.
type reader struct {
	text string
	next int
}

// read returns the next letter or digit. ok is false when the text ends or when something stands
// before it that no number goes across.
func (r *reader) read() (found sign, ok bool) {
	width, before := 0, joined
	for r.next < len(r.text) {
		if char := r.text[r.next]; isLetter(char) || isDigit(char) {
			r.next++
			return sign{char: capital(char), before: before}, true
		}
		char, size := utf8.DecodeRuneInString(r.text[r.next:])
		r.next += size
		if char >= spelledZero && char <= spelledNine {
			return sign{char: plainDigits[char-spelledZero], before: before, spelled: true}, true
		}
		before = max(before, between(char))
		if width++; width > widestGap || before == apart {
			return sign{}, false
		}
	}
	return sign{}, false
}

// between says what a character that is no plain letter or digit does to a number around it.
func between(char rune) gap {
	switch {
	case strings.ContainsRune("\n\r\v\f\u0085\u2028\u2029", char):
		return broken
	case char == utf8.RuneError:
		return apart
	case unicode.IsSpace(char), unicode.IsPunct(char), unicode.IsSymbol(char), unicode.IsControl(char):
		return separated
	}
	return apart // a letter of another alphabet
}
