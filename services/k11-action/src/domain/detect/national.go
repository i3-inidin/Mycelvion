// Numbers a state gives a person. Only numbers whose form and check digits tell them from others are
// searched; a country is added with cases in the corpus first.

package detect

import (
	"regexp"
	"strings"
)

// national is the number of one country.
type national struct {
	form *regexp.Regexp
	// valid checks the number, which it gets with capitals and without marks.
	valid func(number string) bool
}

var nationalNumbers = []national{
	{regexp.MustCompile(`\b[1-8]\d{10}\b`), validBaltic},
	{regexp.MustCompile(`\b[1-9]\d ?\d{3} ?\d{3} ?\d{3}\b`), validGermanTax},
	{regexp.MustCompile(`\b\d\d ?\d{6} ?[A-Za-z] ?\d\d ?\d\b`), validGermanInsurance},
	{regexp.MustCompile(`\b[1-9]\d{3} ?\d{6}\b`), validAustrian},
	{regexp.MustCompile(`\b756[. ]?\d{4}[. ]?\d{4}[. ]?\d\d\b`), validSwiss},
}

// marksInside are what may stand inside such a number.
var marksInside = strings.NewReplacer(" ", "", ".", "")

// nationals finds the numbers.
func nationals(text string) []person {
	var found []person
	for _, each := range nationalNumbers {
		for _, place := range each.form.FindAllStringIndex(text, -1) {
			number := strings.ToUpper(marksInside.Replace(text[place[0]:place[1]]))
			if each.valid(number) {
				found = append(found, person{classNational, number, [2]int{place[0], place[1]}})
			}
		}
	}
	return found
}

// validBaltic checks a personal code of Estonia or Lithuania: century and sex, date of birth, serial
// number, and a digit that is a weighted sum modulo 11, with a second row of weights for the rest 10.
func validBaltic(number string) bool {
	if !born(number[5:7], number[3:5], 12) {
		return false
	}
	rest := weighted(number, 1, 2, 3, 4, 5, 6, 7, 8, 9, 1) % 11
	if rest == 10 {
		rest = weighted(number, 3, 4, 5, 6, 7, 8, 9, 1, 2, 3) % 11 % 10
	}
	return rest == digit(number[10])
}

// validGermanTax checks a tax identification number: of its first ten digits one occurs two or three
// times and no other twice, and the last one is the check digit of ISO 7064, MOD 11,10.
func validGermanTax(number string) bool {
	repeated := 0
	for value := range 10 {
		switch count := strings.Count(number[:10], plainDigits[value:value+1]); {
		case count > 3:
			return false
		case count > 1:
			repeated++
		}
	}
	product := 10
	for place := range 10 {
		sum := (digit(number[place]) + product) % 10
		if sum == 0 {
			sum = 10
		}
		product = 2 * sum % 11
	}
	return repeated == 1 && (11-product)%10 == digit(number[10])
}

// validGermanInsurance checks a number of the pension insurance: area, date of birth, first letter of the
// name as two digits, serial number, and the sum of the digits of all weighted digits modulo 10.
func validGermanInsurance(number string) bool {
	letter := int(number[8]-'A') + 1
	digits := number[:8] + plainDigits[letter/10:letter/10+1] + plainDigits[letter%10:letter%10+1] + number[9:11]
	sum := 0
	for place, weight := range []int{2, 1, 2, 5, 7, 1, 2, 1, 2, 1, 2, 1} {
		product := digit(digits[place]) * weight
		sum += product/10 + product%10
	}
	return born(number[2:4], number[4:6], 12) && sum%10 == digit(number[11])
}

// validAustrian checks a social insurance number: serial number, check digit, and date of birth, with
// months up to 15 for persons whose date is not known.
func validAustrian(number string) bool {
	return born(number[4:6], number[6:8], 15) &&
		weighted(number, 3, 7, 9, 0, 5, 8, 4, 2, 1, 6)%11 == digit(number[3])
}

// validSwiss checks an AHV number, which is a number of the system EAN-13.
func validSwiss(number string) bool {
	return (10-weighted(number, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3)%10)%10 == digit(number[12])
}

// born reports whether two digits each can be a day and a month.
func born(day, month string, months int) bool {
	d, m := 10*digit(day[0])+digit(day[1]), 10*digit(month[0])+digit(month[1])
	return d >= 1 && d <= 31 && m >= 1 && m <= months
}

// weighted returns the sum of the first digits of a number, each times its weight.
func weighted(number string, weights ...int) int {
	sum := 0
	for place, weight := range weights {
		sum += digit(number[place]) * weight
	}
	return sum
}

// digit returns the value of a digit.
func digit(char byte) int { return int(char - '0') }
