// What our log may say about the answer of a provider, and the names of tool calls.

package calls

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/json/v2"
	"regexp"
	"strings"
)

// maxWords bounds what is taken from the answer of a provider.
const maxWords = 8

// wordForm is the form of a name, such as invalid_request_error or messages[2].content. A text that
// repeats a question has spaces, and a longer word is no name.
var wordForm = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,64}$`)

// Reason returns what the error answer of a provider says in the form of names: the kind of the error
// and the field it is about, such as " (invalid_request_error, messages)". The texts of a provider are
// left out, because they can repeat the question; nothing usable gives an empty string. Some providers put
// names beside the answer, such as into a header; those come first.
func Reason(answer []byte, beside ...string) string {
	var words []string
	for _, each := range beside {
		words = append(words, wordsOf(each)...)
	}
	var document any
	if err := json.Unmarshal(answer, &document); err == nil {
		words = append(words, wordsIn(document)...)
	}
	if len(words) == 0 {
		return ""
	}
	return " (" + strings.Join(words[:min(len(words), maxWords)], ", ") + ")"
}

// wordsIn looks for names where providers put them: in the answer itself, and in its members error
// and detail.
func wordsIn(value any) []string {
	var found []string
	switch value := value.(type) {
	case []any:
		for _, each := range value {
			found = append(found, wordsIn(each)...)
		}
	case map[string]any:
		for _, inner := range []string{"error", "detail"} {
			found = append(found, wordsIn(value[inner])...)
		}
		for _, name := range []string{"type", "code", "status", "param", "loc"} {
			found = append(found, wordsOf(value[name])...)
		}
	}
	return found
}

// wordsOf returns a name, or the names in a list.
func wordsOf(value any) []string {
	switch value := value.(type) {
	case string:
		if wordForm.MatchString(value) {
			return []string{value}
		}
	case []any:
		var found []string
		for _, each := range value {
			found = append(found, wordsOf(each)...)
		}
		return found
	}
	return nil
}

// CallID returns the name of a tool call in the form that a family takes: the given name if it fits, or
// one of the given length that is made from it. The same name always becomes the same one, so that a
// proposal and the message that answers it stay together although nothing is kept.
func CallID(id string, form *regexp.Regexp, length int) string {
	if form.MatchString(id) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return base32.StdEncoding.EncodeToString(sum[:])[:length]
}
