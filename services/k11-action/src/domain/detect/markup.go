// Texts with markup, such as the body of a mail in HTML.

package detect

import (
	"html"
	"strings"
)

// comment is the name that stands for a comment, which nobody sees.
const comment = "!--"

// inline are the elements that a reader does not see as a break. What stands around them is one word.
var inline = names(comment + " a abbr b bdi bdo big cite code data del dfn em font i ins kbd label mark q s samp " +
	"small span strike strong sub sup time tt u var wbr")

// names returns the names in a list as a set.
func names(list string) map[string]bool {
	set := map[string]bool{}
	for name := range strings.FieldsSeq(list) {
		set[name] = true
	}
	return set
}

// shown returns what a reader sees of a text with markup: without tags, and with the characters that
// stand there by their names or numbers. ok is false if the text has neither.
func shown(text string) (seen string, ok bool) {
	if !strings.ContainsAny(text, "<&") {
		return "", false
	}
	var without strings.Builder
	for {
		before, rest, found := strings.Cut(text, "<")
		without.WriteString(before)
		if !found {
			break
		}
		name, length := tag(rest)
		switch {
		case length < 0:
			// Nothing ends the tag, so a reader sees nothing of the rest.
			return html.UnescapeString(without.String()), true
		case length == 0:
			without.WriteByte('<')
		case !inline[name]:
			without.WriteByte('\n')
		}
		text = rest[length:]
	}
	return html.UnescapeString(without.String()), true
}

// tag reads the tag that begins behind a "<". length says how far it goes: 0 if none begins there, and
// less if one begins and does not end.
func tag(text string) (name string, length int) {
	if strings.HasPrefix(text, comment) {
		return comment, commented(text)
	}
	named := strings.TrimPrefix(text, "/")
	if named == "" || !isLetter(named[0]) && named[0] != '!' && named[0] != '?' {
		return "", 0
	}
	end := 0
	for end < len(named) && (isLetter(named[end]) || isDigit(named[end])) {
		end++
	}
	return strings.ToLower(named[:end]), closing(text)
}

// commented returns the place behind the end of a comment, or -1. Programs that show HTML accept two
// ends, and the first may use the dashes of the beginning: <!--> is a comment.
func commented(text string) int {
	last := -1
	for _, end := range []string{"-->", "--!>"} {
		if place := strings.Index(text[1:], end); place >= 0 && (last < 0 || 1+place+len(end) < last) {
			last = 1 + place + len(end)
		}
	}
	return last
}

// closing returns the place behind the ">" that ends a tag, or -1. One between the quotes of a value
// does not end it.
func closing(text string) int {
	quote, value := byte(0), false
	for place := range len(text) {
		char := text[place]
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '>':
			return place + 1
		case value && (char == '"' || char == '\''):
			quote, value = char, false
		case char == '=':
			value = true
		case char != ' ' && char != '\t' && char != '\n' && char != '\r':
			value = false
		}
	}
	return -1
}
