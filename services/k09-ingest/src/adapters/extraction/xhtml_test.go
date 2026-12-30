// Tests of reading XHTML: what becomes a block, and what nobody sees.

package extraction

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

func TestXHTMLBecomesBlocks(t *testing.T) {
	for name, wanted := range map[string]struct {
		text   string
		blocks []derivation.Block
		broken bool
	}{
		"nothing": {text: ""},
		"a page without text": {
			text: `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>T</title></head>` +
				`<body><p/>***</body></html>`,
		},
		"headings and paragraphs": {
			text: "<html><head><style>p</style></head><body><h1>Travel\nrules</h1><p>Book  <b>early</b>,<br/>" +
				"al\u00adways.</p><ul><li>One</li><li>Two &amp; &uuml;ber</li></ul><script>alert(1)</script>loose" +
				"</body></html>",
			blocks: []derivation.Block{
				{Text: "Travel rules", Heading: 1}, {Text: "Book early,\nalways."}, {Text: "One"}, {Text: "Two & über"},
				{Text: "loose"},
			},
		},
		"a plain text": {
			text:   "<body><p>First line\nsecond line\n\n \n  another\tparagraph\n</p></body>",
			blocks: []derivation.Block{{Text: "First line\nsecond line"}, {Text: "another paragraph"}},
		},
		"pages": {
			text: `<body><div class="page"><p>one</p></div><div class="page"><h2>two</h2><div>more</div></div>` +
				`<div class="slide-content">three</div><div class="slide-notes">notes</div></body>`,
			blocks: []derivation.Block{
				{Text: "one", Page: 1}, {Text: "two", Heading: 2, Page: 2}, {Text: "more", Page: 2},
				{Text: "three", Page: 3}, {Text: "notes", Page: 3},
			},
		},
		"tables": {
			text: "<body>Prices<table><tr><th>City</th><th>Price</th></tr>" +
				"<tr><td><p>Tartu\n</p></td><td/><td>12</td></tr><tr><td>-</td><td/></tr>" +
				"<tr><td><table><tr><td>a</td><td>b</td></tr></table></td><td>c</td></tr></table>end</body>",
			blocks: []derivation.Block{
				{Text: "Prices"}, {Text: "City | Price"}, {Text: "Tartu | | 12"}, {Text: "a | b | c"}, {Text: "end"},
			},
		},
		"an early end": {
			text:   "<body><p>complete</p><p>not comp",
			blocks: []derivation.Block{{Text: "complete"}, {Text: "not comp"}},
			broken: true,
		},
	} {
		blocks, whole := read(wanted.text, "")
		if !slices.Equal(blocks, wanted.blocks) || whole == wanted.broken {
			t.Errorf("%s: whole %t, %+v", name, whole, blocks)
		}
	}
	if blocks, _ := read("<p>text</p>", "mail/a.txt"); len(blocks) != 1 || blocks[0].Part != "mail/a.txt" {
		t.Errorf("the part is missing: %+v", blocks)
	}
}
