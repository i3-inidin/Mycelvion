// The model of the stand. What it answers depends only on what it gets: it copies lines of the passages that
// have the words of the question. It is also careless in two ways in which real models are, so that the
// assistant has something to refuse: it claims something when the passages have only a part of the words, and
// it names as its source what a passage names, not the passage.

package outside

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// ModelsAddress is where the provider answers from whom the operator buys models.
	ModelsAddress = "https://" + ModelsHost + "/v1"
	// Reader is its model that answers from passages.
	Reader = "stand-reader"
	// Embedder is its model that makes vectors.
	Embedder = "stand-embedder"

	// telling is the length from which on a word of a question counts. Shorter ones are in every text.
	telling = 5
	// mostLines is how many lines an answer copies at most.
	mostLines = 10
)

var (
	// begun finds the line in front of a passage: K10 writes there its name and a mark that nobody else
	// knows (K10 LLD 3.5).
	begun = regexp.MustCompile(`\[begin (\S+) (\S+)\]\n`)
	// numbered is the name of a text that is no passage of a source, such as an earlier answer.
	numbered = regexp.MustCompile(`^[0-9]+$`)
	// named finds the source that a line names for what it says.
	named = regexp.MustCompile(`^According to (\S+) `)
	// quoted finds the words that a rubric quotes.
	quoted = regexp.MustCompile(`"([^"]+)"`)
)

// piece is a text that the model gets besides the question.
type piece struct{ name, text string }

// piecesOf returns the texts between their marks. The first line of each says what it is, and is left out.
func piecesOf(material string) []piece {
	var found []piece
	for {
		place := begun.FindStringSubmatchIndex(material)
		if place == nil {
			return found
		}
		name, mark := material[place[2]:place[3]], material[place[4]:place[5]]
		text, rest, ended := strings.Cut(material[place[1]:], "\n[end "+name+" "+mark+"]")
		if !ended {
			return found
		}
		_, content, _ := strings.Cut(text, "\n")
		found, material = append(found, piece{name, content}), rest
	}
}

// wordsOf returns the words of a question that say what it is about.
func wordsOf(question string) []string {
	apart := func(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsDigit(letter) }
	words := strings.FieldsFunc(strings.ToLower(question), apart)
	return slices.DeleteFunc(words, func(word string) bool { return utf8.RuneCountInString(word) < telling })
}

// respond is the skill of the model Reader: it does the three things that the assistant asks of a model (K05
// LLD 2), and judges tests of agents (K08 LLD 4.3). It tells them apart by the form of the answer.
func respond(messages []string, schema map[string]any) (string, bool) {
	if len(messages) < 2 {
		return "", false
	}
	form, _ := schema["properties"].(map[string]any)
	question, material := messages[len(messages)-1], messages[len(messages)-2]
	var answer any
	switch {
	case form["queries"] != nil:
		answer = planned(question)
	case form["claims"] != nil:
		answer = drafted(question, piecesOf(material))
	case form["judgement"] != nil:
		answer = judged(piecesOf(material))
	case form["points"] != nil:
		answer = assessed(question, material)
	default:
		return "", false
	}
	text, err := json.Marshal(answer)
	if err != nil {
		panic(fmt.Sprintf("the model of the stand cannot write its answer: %v", err))
	}
	return string(text), true
}

// questionOf returns the question of a person from the last message, which is a JSON document.
func questionOf(message string) string {
	var request struct {
		Question string `json:"question"`
	}
	if err := json.Unmarshal([]byte(message), &request); err != nil {
		return ""
	}
	return request.Question
}

// plan is how the assistant searches for an answer.
type plan struct {
	Question string   `json:"question"`
	Queries  []string `json:"queries"`
	Task     string   `json:"task"`
	Class    string   `json:"data_class"`
	Earlier  bool     `json:"earlier_sources"`
	Remember []string `json:"remember"`
}

// planned searches once for the words of the question.
func planned(message string) plan {
	question := questionOf(message)
	made := plan{Question: question, Task: "answer", Class: "internal"}
	if words := wordsOf(question); len(words) > 0 {
		made.Queries = []string{strings.Join(words, " ")}
	}
	return made
}

// draft is an answer to a question. It never has a contradiction, because the model looks for none.
type draft struct {
	Insufficient  bool    `json:"insufficient"`
	Contradiction any     `json:"contradiction"`
	Claims        []claim `json:"claims"`
}

// claim is a sentence with the passages that it is said to rest on.
type claim struct {
	Text     string   `json:"text"`
	Passages []string `json:"passages"`
}

// drafted answers with every line that has all words of the question. If there is none, but a passage has
// some of the words, the model claims something about all of them that the passage does not say.
func drafted(message string, passages []piece) draft {
	words := wordsOf(questionOf(message))
	var copied, guessed []claim
	for _, each := range passages {
		if numbered.MatchString(each.name) {
			continue
		}
		for line := range strings.Lines(each.text) {
			line = strings.TrimSpace(line)
			switch common := shared(line, words); {
			case common == 0:
			case common == len(words):
				copied = append(copied, claim{line, []string{sourceOf(line, each.name)}})
			case guessed == nil:
				guess := "It is well known: " + strings.Join(words, " and ") + "."
				guessed = append(guessed, claim{guess, []string{each.name}})
			}
		}
	}
	if copied == nil {
		copied = guessed
	}
	return draft{Insufficient: copied == nil, Claims: copied[:min(len(copied), mostLines)]}
}

// shared counts the words that a line has.
func shared(line string, words []string) int {
	count := 0
	for _, word := range words {
		if strings.Contains(strings.ToLower(line), word) {
			count++
		}
	}
	return count
}

// sourceOf returns the source that a line names, or else the passage that it is from.
func sourceOf(line, passage string) string {
	if found := named.FindStringSubmatch(line); found != nil {
		return found[1]
	}
	return passage
}

// judgement is whether passages support a claim.
type judgement struct {
	Judgement string `json:"judgement"`
}

// judged looks for the first text, which is the claim, in the others.
func judged(pieces []piece) judgement {
	if len(pieces) < 2 || pieces[0].text == "" {
		return judgement{"unsupported"}
	}
	says := func(passage piece) bool { return strings.Contains(passage.text, pieces[0].text) }
	if slices.ContainsFunc(pieces[1:], says) {
		return judgement{"supported"}
	}
	return judgement{"unsupported"}
}

// assessment is what a judge of a test says: a reason first, and then 1 to 5 points.
type assessment struct {
	Reason string `json:"reason"`
	Points int    `json:"points"`
}

// assessed looks for the words that a rubric quotes in the last text, which is what the agent did. What stands only in
// the texts before, such as what the agent was given, does not count.
func assessed(rubric, material string) assessment {
	words, places := quoted.FindStringSubmatch(rubric), begun.FindAllStringIndex(material, -1)
	if words != nil && places != nil && strings.Contains(material[places[len(places)-1][1]:], words[1]) {
		return assessment{"The agent has done what the rubric quotes.", 5}
	}
	return assessment{"Nothing that the agent did has the words of the rubric.", 1}
}
