// Conversations for interfaces in which two sides take turns (K10 LLD 1.2).

package calls

// Turn is what one side says until it is the turn of the other one.
type Turn struct {
	// Assistant is set when it is the turn of the model.
	Assistant bool
	Messages  []Message
}

// Turns sorts a conversation. Instructions have a place of their own in these interfaces. The answers to
// all proposals of a message belong into the turn that follows it, and before any other text, so
// messages of one side that follow each other become one turn.
func Turns(messages []Message) (instructions []string, turns []Turn) {
	for _, each := range messages {
		if each.Role == "system" {
			instructions = append(instructions, each.Content)
			continue
		}
		isAssistant := each.Role == "assistant"
		if last := len(turns) - 1; last >= 0 && turns[last].Assistant == isAssistant {
			turns[last].Messages = append(turns[last].Messages, each)
			continue
		}
		turns = append(turns, Turn{isAssistant, []Message{each}})
	}
	return instructions, turns
}
