// Reading the XHTML of Tika: it becomes headings, paragraphs and rows of tables, each with its page.

package extraction

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

// softHyphen marks where a word may be divided. Within a word it would keep a search from finding it.
const softHyphen = "\u00ad"

var (
	// hidden are the elements whose text nobody sees.
	hidden = []string{"head", "script", "style"}
	// borders are the elements that begin and end a paragraph.
	borders = []string{
		"address", "article", "aside", "blockquote", "body", "dd", "div", "dl", "dt", "figcaption", "figure",
		"footer", "form", "header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "table", "ul",
	}
	// pages are the classes of the elements that hold a page, a sheet or a slide.
	pages = []string{"page", "slide-content"}
)

// reader collects the blocks of a part.
type reader struct {
	part   string
	blocks []derivation.Block

	// open is the text of the block that still grows, heading its level and page its page.
	open    strings.Builder
	heading int
	page    int
	// hidden counts the open elements whose text nobody sees.
	hidden int
	// cells counts the cells of every row that is open, because a table can be in a cell of another.
	cells []int
}

// read returns the blocks of a part. It is not whole when the XHTML ends too early or is broken; then the
// blocks are those before that place.
func read(text, part string) (blocks []derivation.Block, whole bool) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict, decoder.AutoClose, decoder.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	r := reader{part: part}
	for {
		token, err := decoder.Token()
		if err != nil {
			r.close()
			return r.blocks, errors.Is(err, io.EOF)
		}
		switch found := token.(type) {
		case xml.StartElement:
			r.begin(found)
		case xml.EndElement:
			r.end(found.Name.Local)
		case xml.CharData:
			r.add(string(found))
		}
	}
}

// begin handles the start of an element.
func (r *reader) begin(element xml.StartElement) {
	name := element.Name.Local
	switch {
	case slices.Contains(hidden, name):
		r.hidden++
	case name == "tr":
		r.border()
		r.cells = append(r.cells, 0)
	case name == "td" || name == "th":
		if row := len(r.cells) - 1; row >= 0 {
			if r.cells[row] > 0 {
				r.add(" | ")
			}
			r.cells[row]++
		}
	case name == "br":
		r.add("\n")
	case level(name) > 0:
		r.border()
		r.heading = level(name)
	case slices.Contains(borders, name):
		r.border()
		if name == "div" && slices.ContainsFunc(element.Attr, func(attribute xml.Attr) bool {
			return attribute.Name.Local == "class" && slices.Contains(pages, attribute.Value)
		}) {
			r.page++
		}
	}
}

// end handles the end of an element.
func (r *reader) end(name string) {
	switch {
	case slices.Contains(hidden, name):
		r.hidden--
	case name == "tr" && len(r.cells) > 0:
		r.cells = r.cells[:len(r.cells)-1]
		r.border()
	case level(name) > 0:
		r.border()
		r.heading = 0
	case slices.Contains(borders, name):
		r.border()
	}
}

// add adds text to the open block. A row of a table is one line.
func (r *reader) add(text string) {
	if r.hidden > 0 {
		return
	}
	if len(r.cells) > 0 {
		text = strings.ReplaceAll(text, "\n", " ")
	}
	r.open.WriteString(text)
}

// border ends the open block, or only the word when it is within a row.
func (r *reader) border() {
	if len(r.cells) > 0 {
		r.add(" ")
		return
	}
	r.close()
}

// close ends the open block. An empty line divides it, as in a text without any elements; a heading is
// always one line.
func (r *reader) close() {
	lines := strings.Split(strings.ReplaceAll(r.open.String(), softHyphen, ""), "\n")
	r.open.Reset()
	if r.heading > 0 {
		lines = []string{strings.Join(lines, " ")}
	}
	var paragraph []string
	for _, line := range append(lines, "") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			paragraph = append(paragraph, line)
			continue
		}
		r.keep(strings.Join(paragraph, "\n"))
		paragraph = nil
	}
}

// keep adds a block, unless there is neither a letter nor a digit in it.
func (r *reader) keep(text string) {
	if strings.ContainsFunc(text, func(each rune) bool { return unicode.IsLetter(each) || unicode.IsNumber(each) }) {
		r.blocks = append(r.blocks, derivation.Block{Text: text, Heading: r.heading, Page: r.page, Part: r.part})
	}
}

// level returns the level of a heading, or 0 for every other element.
func level(name string) int {
	if len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6' {
		return int(name[1] - '0')
	}
	return 0
}
