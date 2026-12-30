// Numbers that a text has in words, German or English.

package detect

import (
	"strings"
	"unicode"
)

// longestLetters is the length of the longest group of letters that can be part of an account number
// next to words, e.g. the bank in "GB twenty nine NWBK".
const longestLetters = 4

// otherWord stands for a word that belongs to no number. It ends a number, because it is a letter of
// another alphabet.
const otherWord = " \u03a9"

// numberWord is a number as a word.
type numberWord struct {
	digits string
	// open says that a one can follow: eighty is 80, and eighty nine is 89.
	open bool
	// one says that it can follow such a number.
	one bool
}

var (
	numberWords = readNumberWords()
	longestWord = longestOf(numberWords)
)

// readNumberWords builds the words from 0 to 99. A folded text has no umlauts: it says fuenf or funf.
func readNumberWords() map[string]numberWord {
	german := [][]string{
		{"null"}, {"eins"}, {"zwei", "zwo"}, {"drei"}, {"vier"}, {"fuenf", "funf"}, {"sechs"}, {"sieben"}, {"acht"},
		{"neun"}, {"zehn"}, {"elf"}, {"zwoelf", "zwolf"}, {"dreizehn"}, {"vierzehn"}, {"fuenfzehn", "funfzehn"},
		{"sechzehn"}, {"siebzehn"}, {"achtzehn"}, {"neunzehn"},
	}
	germanTens := [][]string{
		{"zwanzig"}, {"dreissig"}, {"vierzig"}, {"fuenfzig", "funfzig"}, {"sechzig"}, {"siebzig"}, {"achtzig"},
		{"neunzig"},
	}
	english := strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen " +
		"fourteen fifteen sixteen seventeen eighteen nineteen")
	englishTens := strings.Fields("twenty thirty forty fifty sixty seventy eighty ninety")

	words := map[string]numberWord{"oh": {digits: "0"}}
	for value, names := range german {
		for _, name := range names {
			words[name] = numberWord{digits: digits(value)}
		}
	}
	for index, tens := range germanTens {
		for _, ten := range tens {
			words[ten] = numberWord{digits: digits(10 * (index + 2))}
			words["einund"+ten] = numberWord{digits: digits(10*(index+2) + 1)}
			for value, names := range german[2:10] {
				for _, name := range names {
					words[name+"und"+ten] = numberWord{digits: digits(10*(index+2) + value + 2)}
				}
			}
		}
	}
	for value, name := range english {
		words[name] = numberWord{digits: digits(value), one: value >= 1 && value <= 9}
	}
	for index, name := range englishTens {
		words[name] = numberWord{digits: digits(index + 2), open: true}
	}
	return words
}

// spelledDigits are the digits by their value, the way words are noted: three bytes each.
const spelledDigits = "\uff10\uff11\uff12\uff13\uff14\uff15\uff16\uff17\uff18\uff19"

// digits writes a number the way words are noted, so that it can be told from digits of the text.
func digits(value int) string {
	if value >= 10 {
		return digits(value/10) + digits(value%10)
	}
	return spelledDigits[3*value : 3*value+3]
}

// longestOf returns the length of the longest word.
func longestOf(words map[string]numberWord) int {
	longest := 0
	for word := range words {
		longest = max(longest, len(word))
	}
	return longest
}

// spoken returns a folded text with digits in place of its number words, so that a number in words is
// found like any other. Groups of digits and short groups of letters stay, other words end a number.
func spoken(text string) string {
	var told strings.Builder
	open := false
	settle := func() {
		if open {
			told.WriteString(digits(0))
		}
		open = false
	}
	for word := range strings.FieldsFuncSeq(text, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsNumber(char)
	}) {
		numbers := numbersIn(word)
		if len(numbers) == 0 && len(word) > longestLetters {
			// The country can be written together with the words: DEeightnine.
			if numbers = numbersIn(word[2:]); len(numbers) > 0 {
				settle()
				told.WriteString(" " + word[:2])
			}
		}
		for _, each := range numbers {
			if !each.one {
				settle()
			}
			told.WriteString(each.digits)
			open = each.open
		}
		if len(numbers) > 0 {
			continue
		}
		settle()
		if len(word) > longestLetters && !strings.ContainsAny(word, "0123456789") {
			told.WriteString(otherWord)
			continue
		}
		told.WriteString(" " + word)
	}
	settle()
	return told.String()
}

// numbersIn takes a word apart into numbers, also when they are written together. It returns nothing
// if any part of the word is no number.
func numbersIn(word string) []numberWord {
	word = strings.ReplaceAll(strings.ToLower(word), "\u00df", "ss")
	if found, ok := numberWords[word]; ok {
		return []numberWord{found}
	}
	var found []numberWord
	for len(word) > 0 {
		length := min(len(word), longestWord)
		for ; length > 2; length-- {
			if each, ok := numberWords[word[:length]]; ok {
				found = append(found, each)
				break
			}
		}
		if length <= 2 {
			return nil
		}
		word = word[length:]
	}
	return found
}
