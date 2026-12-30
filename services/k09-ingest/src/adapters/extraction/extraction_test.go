// Tests of the extraction with a real Tika: texts of the usual formats, and documents that nobody can
// read.

package extraction_test

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/extraction"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// open returns the extraction of a unit.
func open(t *testing.T) *extraction.Texts {
	t.Helper()
	installation := servicetest.New(t)
	var texts *extraction.Texts
	_, err := unittest.Run(t, installation, "k09-ingest", knowledgetest.StartExtraction(t, installation),
		func(_ context.Context, base *unit.Base) error {
			texts = extraction.Open(base)
			return base.Settings.Err()
		})
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

func TestTextsOfUsualFormats(t *testing.T) {
	texts := open(t)
	const page = "<html><head><title>Hidden</title></head><body><h2>Trains</h2><p>Second class.</p><table>" +
		"<tr><td>Tartu</td><td>12</td></tr></table></body></html>"
	for name, wanted := range map[string]struct {
		mediaType string
		content   []byte
		blocks    []derivation.Block
	}{
		"text": {"text/plain; charset=utf-8", []byte("Züge sind frei.\n\nImmer."), []derivation.Block{
			{Text: "Züge sind frei."}, {Text: "Immer."},
		}},
		"HTML": {"text/html", []byte(page), []derivation.Block{
			{Text: "Trains", Heading: 2}, {Text: "Second class."}, {Text: "Tartu | 12"},
		}},
		"Word": {word, docx(t, "Travel", "Trains are free."), []derivation.Block{
			{Text: "Travel", Heading: 1}, {Text: "Trains are free."},
		}},
		"PDF": {"application/pdf", pdf("The first page.", "The second page."), []derivation.Block{
			{Text: "The first page.", Page: 1}, {Text: "The second page.", Page: 2},
		}},
		"mail": {"message/rfc822", []byte(mail), []derivation.Block{
			{Text: "The ticket is attached."}, {Text: "Seat 12 in coach 7.", Part: "ticket.txt"},
		}},
		"an unknown media type": {"a file", []byte("Some words."), []derivation.Block{{Text: "Some words."}}},
	} {
		text, err := texts.Read(servicetest.Run(t), wanted.content, wanted.mediaType)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !text.Complete || !regexp.MustCompile(`^tika/4[0-9.]*\+passages/1$`).MatchString(text.Generator) {
			t.Errorf("%s: complete %t, made by %s", name, text.Complete, text.Generator)
		}
		for _, block := range wanted.blocks {
			if !contains(text.Blocks, block) {
				t.Errorf("%s: %+v is missing in %+v", name, block, text.Blocks)
			}
		}
		if strings.Contains(joined(text.Blocks), "Hidden") {
			t.Errorf("%s: %+v", name, text.Blocks)
		}
	}
}

// contains reports whether a block is there.
func contains(blocks []derivation.Block, wanted derivation.Block) bool {
	for _, block := range blocks {
		if block == wanted {
			return true
		}
	}
	return false
}

// joined returns the text of blocks.
func joined(blocks []derivation.Block) string {
	var all strings.Builder
	for _, block := range blocks {
		all.WriteString(block.Text)
	}
	return all.String()
}

func TestBrokenOriginalsAreUnreadable(t *testing.T) {
	texts := open(t)
	broken := pdf("Text")[:40]
	_, err := texts.Read(servicetest.Run(t), broken, "application/pdf")
	if !errors.Is(err, derivation.ErrUnreadable) {
		t.Errorf("a broken document is answered with %v", err)
	}
	text, err := texts.Read(servicetest.Run(t), nil, "text/plain")
	if err != nil || len(text.Blocks) != 0 || !text.Complete {
		t.Errorf("an empty text is %+v, %v", text, err)
	}
	attached := strings.NewReplacer("Seat 12 in coach 7.", string(broken), "ticket.txt", "ticket.pdf").Replace(mail)
	text, err = texts.Read(servicetest.Run(t), []byte(attached), "message/rfc822")
	if err != nil || text.Complete || !contains(text.Blocks, derivation.Block{Text: "The ticket is attached."}) {
		t.Errorf("a mail with a broken attachment is %+v, %v", text, err)
	}
}

func TestAnExtractionThatIsAway(t *testing.T) {
	texts := open(t)
	knowledgetest.Outage(t, knowledgetest.Extraction, func() {
		_, err := texts.Read(servicetest.Run(t), []byte("Text"), "text/plain")
		if found, known := problem.As(err); !known || found.Code != "k09.unavailable.provider" {
			t.Errorf("without the program the answer is %v", err)
		}
	})
	knowledgetest.Await(t, "the extraction", func() bool {
		text, err := texts.Read(servicetest.Run(t), []byte("Text"), "text/plain")
		return err == nil && len(text.Blocks) == 1
	})
}
