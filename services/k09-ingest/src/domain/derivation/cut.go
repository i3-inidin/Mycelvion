// Cutting: a text becomes passages, the parts that K09 finds and gives out (K09 LLD 2.1).

package derivation

import (
	"strings"
	"unicode"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
)

const (
	// longest is the number of characters a passage has at most, and longestPath that of its path.
	longest     = 1200
	longestPath = 300
	// most is the number of passages of a text. What goes beyond it is left out, and the text counts as
	// incomplete.
	most = 20_000
)

// Text is what can be read of a content.
type Text struct {
	Blocks []Block
	// Generator is what has read it, with its version.
	Generator string
	// Complete is false when a part of the content could not be read.
	Complete bool
}

// Block is a paragraph, a heading or a row of a table.
type Block struct {
	Text string
	// Heading is the level of a heading from 1 to 6, and 0 for everything else.
	Heading int
	// Page is the number of the page, slide or sheet, or 0 when the format has none.
	Page int
	// Part names what is packed into the item, e.g. an attachment. It is empty for the item itself.
	Part string
}

// Cut divides a text into passages. A passage ends with a paragraph wherever that is possible, and it
// never goes beyond a section, a page or a part. Its range counts the characters of all blocks, joined by
// line breaks.
func (t *Text) Cut(of knowledge.Input, language string) ([]knowledge.Passage, error) {
	var c cutter
	for _, block := range t.Blocks {
		c.add(block)
		if len(c.passages) >= most {
			break
		}
	}
	c.close()
	if len(c.passages) > most {
		c.passages, t.Complete = c.passages[:most], false
	}
	for index, passage := range c.passages {
		passage.Object, passage.Revision, passage.Language = of.Object, of.Revision, language
		var err error
		if c.passages[index], err = passage.Identified(); err != nil {
			return nil, err
		}
	}
	return c.passages, nil
}

// cutter collects blocks into passages.
type cutter struct {
	passages []knowledge.Passage
	// next is the place of the next block in the whole text.
	next int

	// part, page and headings say where the text is at the moment.
	part     string
	page     int
	headings [6]string

	// open is the text of the passage that still grows, and start its place. It has a body once there is
	// more in it than headings.
	open  []rune
	start int
	body  bool
}

// add adds a block.
func (c *cutter) add(block Block) {
	text := []rune(block.Text)
	if block.Part != c.part {
		c.close()
		c.headings = [6]string{}
	}
	if block.Page != c.page || (block.Heading > 0 && c.body) || c.full(len(text)) {
		c.close()
	}
	c.part, c.page = block.Part, block.Page
	if level := block.Heading; level > 0 {
		clear(c.headings[level-1:])
		c.headings[level-1] = block.Text
	}
	if len(c.open) > 0 {
		c.open = append(c.open, '\n')
	} else {
		c.start = c.next
	}
	c.next += len(text) + 1
	for len(c.open)+len(text) > longest {
		end := border(text, longest-len(c.open))
		c.open = append(c.open, text[:end]...)
		for end < len(text) && unicode.IsSpace(text[end]) {
			end++
		}
		text = text[end:]
		c.close()
		c.start = c.next - 1 - len(text)
	}
	c.open = append(c.open, text...)
	c.body = c.body || block.Heading == 0
}

// full reports whether a block of this size belongs into the next passage. Headings stay with the text
// that follows, unless they alone take up most of the passage.
func (c *cutter) full(size int) bool {
	return len(c.open)+1+size > longest && (c.body || len(c.open) > longest/2)
}

// close ends the passage that is open.
func (c *cutter) close() {
	if len(c.open) > 0 {
		c.passages = append(c.passages, knowledge.Passage{
			Position: len(c.passages), Start: c.start, End: c.start + len(c.open), Page: c.page, Path: c.path(),
			Text: string(c.open),
		})
	}
	c.open, c.body = c.open[:0], false
}

// path returns where the text is at the moment: its part and the headings above it.
func (c *cutter) path() string {
	var steps []string
	for _, step := range append([]string{c.part}, c.headings[:]...) {
		if step != "" {
			steps = append(steps, step)
		}
	}
	path := []rune(strings.Join(steps, " / "))
	return string(path[:min(len(path), longestPath)])
}

// border returns where a block is divided that is longer than the room for it: at the last line break in
// the second half of the room, else after the last sentence, else between two words.
func border(text []rune, room int) int {
	sentence, word := 0, 0
	for at := room; at > room/2; at-- {
		if text[at] == '\n' {
			return at
		}
		if !unicode.IsSpace(text[at]) {
			continue
		}
		if word == 0 {
			word = at
		}
		if sentence == 0 && strings.ContainsRune(".!?", text[at-1]) {
			sentence = at
		}
	}
	switch {
	case sentence > 0:
		return sentence
	case word > 0:
		return word
	}
	return room
}
