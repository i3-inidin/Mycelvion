// Texts in Base64 inside a text.

package detect

import (
	"iter"
	"slices"
)

const (
	// shortestRun is how many signs of Base64 the shortest account number needs (15 bytes).
	shortestRun = 20
	// deepest is how many times something can be encoded and is still read.
	deepest = 2
)

// decoded returns what the runs of Base64 in a text say, in both alphabets and with or without
// padding. Blanks and ends of lines do not end a run, because mail breaks long ones. Where in a run a
// text begins is not known either, so each run is read from its first four signs on.
func decoded(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		var run []byte
		for place := 0; place <= len(text); place++ {
			if place < len(text) {
				if value, ok := sixBits(text[place]); ok {
					run = append(run, value)
					continue
				}
				if char := text[place]; char == ' ' || char == '\n' || char == '\r' || char == '\t' {
					continue
				}
			}
			for start := 0; start < 4 && len(run)-start >= shortestRun; start++ {
				if !yield(decode(run[start:])) {
					return
				}
			}
			run = run[:0]
		}
	}
}

// decode puts the values of a run together; what is left at its end is no whole byte.
func decode(run []byte) string {
	said := make([]byte, 0, len(run)/4*3)
	for four := range slices.Chunk(run, 4) {
		if len(four) > 1 {
			said = append(said, four[0]<<2|four[1]>>4)
		}
		if len(four) > 2 {
			said = append(said, four[1]<<4|four[2]>>2)
		}
		if len(four) > 3 {
			said = append(said, four[2]<<6|four[3])
		}
	}
	return string(said)
}

// sixBits returns the value of a sign of Base64, in the standard or the URL alphabet.
func sixBits(char byte) (byte, bool) {
	switch {
	case char >= 'A' && char <= 'Z':
		return char - 'A', true
	case char >= 'a' && char <= 'z':
		return char - 'a' + 26, true
	case isDigit(char):
		return char - '0' + 52, true
	case char == '+' || char == '-':
		return 62, true
	case char == '/' || char == '_':
		return 63, true
	}
	return 0, false
}
