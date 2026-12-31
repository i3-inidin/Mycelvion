// Account numbers (IBAN, ISO 13616) as they stand in a text.

package detect

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// structures says what follows the two letters and the two check digits in the account numbers of each
// country, as in the IBAN registry: digits (n), letters (a) or either (c). Structure and check digits
// together keep order numbers and hashes from looking like accounts.
const structures = `
	AD 8n12c      AE 19n        AL 8n16c      AT 16n        AZ 4a20c      BA 16n
	BE 12n        BG 4a6n8c     BH 4a14c      BI 23n        BR 23n1a1c    BY 4c4n16c
	CH 5n12c      CR 18n        CY 8n16c      CZ 20n        DE 18n        DJ 23n
	DK 14n        DO 4c20n      EE 16n        EG 25n        ES 20n        FI 14n
	FK 2a12n      FO 14n        FR 10n11c2n   GB 4a14n      GE 2a16n      GI 4a15c
	GL 14n        GR 7n16c      GT 24c        HN 4a20n      HR 17n        HU 24n
	IE 4a14n      IL 19n        IQ 4a15n      IS 22n        IT 1a10n12c   JO 4a4n18c
	KW 4a22c      KZ 3n13c      LB 4n20c      LC 4a24c      LI 5n12c      LT 16n
	LU 3n13c      LV 4a13c      LY 21n        MC 10n11c2n   MD 20c        ME 18n
	MK 3n10c2n    MN 16n        MR 23n        MT 4a5n18c    MU 4a19n3a    NI 4a20n
	NL 4a10n      NO 11n        OM 3n16c      PK 4a16c      PL 24n        PS 4a21c
	PT 21n        QA 4a21c      RO 4a16c      RS 18n        RU 14n15c     SA 2n18c
	SC 4a20n3a    SD 14n        SE 20n        SI 15n        SK 20n        SM 1a10n12c
	SO 19n        ST 21n        SV 4a20n      TL 19n        TN 20n        TR 6n16c
	UA 6n19c      VA 18n        VG 4a16n      XK 16n        YE 4a4n18c
`

// longestNumber is the length of the longest account number the standard allows.
const longestNumber = 34

// table has the class of every sign of an account number by the two letters of its country.
type table [26][26]string

var countries = readStructures(structures)

// readStructures writes every structure out, sign by sign, with letters and check digits.
func readStructures(text string) table {
	var read table
	for each := range slices.Chunk(strings.Fields(text), 2) {
		country, classes, count := each[0], "aann", 0
		for _, char := range each[1] {
			if char >= '0' && char <= '9' {
				count = count*10 + int(char-'0')
				continue
			}
			classes += strings.Repeat(string(char), count)
			count = 0
		}
		read[country[0]-'A'][country[1]-'A'] = classes
	}
	return read
}

// Forms in which an account number is written.
const (
	formPlain     = "plain"
	formSeparated = "separated"
	formSplit     = "split"
	formBase64    = "base64"
	formWords     = "words"
)

// account is an account number in a text, with the way in which it is written.
type account struct {
	person
	form string
}

// accountNumber returns an account number that does not stand in the text sign by sign.
func accountNumber(number, form string) account {
	return account{person{class: classIBAN, value: number}, form}
}

// hidden returns the account numbers that a text has in words or encoded. depth counts how often the
// text has been decoded already.
func hidden(text string, depth int) []account {
	var found []account
	for _, each := range written(spoken(text)) {
		if each.form == formWords {
			found = append(found, accountNumber(each.value, formWords))
		}
	}
	if depth == deepest {
		return found
	}
	for inner := range decoded(text) {
		if utf8.ValidString(inner) { // otherwise it is a picture or the like
			inner = fold(inner)
		}
		for _, each := range slices.Concat(written(inner), hidden(inner, depth+1)) {
			found = append(found, accountNumber(each.value, formBase64))
		}
	}
	return found
}

// written returns the account numbers that stand in a text sign by sign.
func written(text string) []account {
	var found []account
	for place := 0; place < len(text); {
		if each, ok := accountAt(text, place); ok {
			found = append(found, each)
			place = each.place[1]
			continue
		}
		place++
	}
	return found
}

// accountAt reads an account number that begins at a place of a text. It may stand in the middle of
// other signs: whoever hides one does not leave a blank before it.
func accountAt(text string, place int) (account, bool) {
	if !isLetter(text[place]) {
		return account{}, false
	}
	var number [longestNumber]byte
	from := reader{text: text, next: place}
	classes, widest, spelled, length := "aa", joined, false, 0
	for ; length < len(classes); length++ {
		next, ok := from.read()
		if !ok || !next.fits(classes[length]) {
			return account{}, false
		}
		number[length], spelled = next.char, spelled || next.spelled
		if length > 0 {
			widest = max(widest, next.before)
		}
		if length == 1 {
			if classes = countries[number[0]-'A'][number[1]-'A']; classes == "" {
				return account{}, false
			}
		}
	}
	if !checks(number[:length]) {
		return account{}, false
	}
	found := accountNumber(string(number[:length]), formPlain)
	found.place = [2]int{place, from.next}
	switch {
	case spelled:
		found.form = formWords
	case widest == broken:
		found.form = formSplit
	case widest == separated:
		found.form = formSeparated
	}
	return found, true
}

// checks reports whether the check digits are right: the number modulo 97 is 1 when the first four
// signs stand at its end and letters count from 10.
func checks(number []byte) bool {
	rest := 0
	for _, char := range slices.Concat(number[4:], number[:4]) {
		if isDigit(char) {
			rest = (rest*10 + int(char-'0')) % 97
		} else {
			rest = (rest*100 + int(char-'A') + 10) % 97
		}
	}
	return rest == 1
}
