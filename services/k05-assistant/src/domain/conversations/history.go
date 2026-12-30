// What a model gets to see of a conversation.

package conversations

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// historyLength is how many characters of earlier turns a model gets at most (K05 LLD 6).
const historyLength = 24_000

// History returns the turns before a question as texts, the oldest first. The oldest ones are left out when
// all together are too long. The texts are made from what people and sources said, so for a model they
// are data like a source.
func History(turns []Turn) []string {
	var texts []string
	left := historyLength
	for _, turn := range slices.Backward(turns) {
		text := describe(turn)
		length := utf8.RuneCountInString(text)
		if length > left && len(texts) == 0 {
			// Without the last answer nobody understands a question about it.
			text, length = string([]rune(text)[:left]), left
		}
		if length > left {
			break
		}
		left -= length
		texts = append(texts, text)
	}
	slices.Reverse(texts)
	return texts
}

// describe returns a turn as a text.
func describe(turn Turn) string {
	var text strings.Builder
	text.WriteString("Question: " + turn.Answer.Question + "\nAnswer:")
	if len(turn.Answer.Claims) == 0 {
		text.WriteString(" none")
	}
	for _, claim := range turn.Answer.Claims {
		text.WriteString("\n- " + claim.Text)
	}
	return text.String()
}
