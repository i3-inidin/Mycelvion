// Package extraction reads the texts of originals with Apache Tika (K09 LLD 1 and 3.1). The program gets a
// content in the clear, keeps nothing of it, and answers with its text as XHTML: one part for the item
// itself, and one for each document that is packed into it.
package extraction

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/program"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

const (
	// timeout bounds one request. Tika gives up a text earlier and says why.
	timeout = 110 * time.Second
	// cutting is the version of the way in which this unit makes passages of a text. Whoever changes the
	// way gives it the next number.
	cutting = "passages/1"
	// failure begins the name of everything that Tika could not read, or not completely.
	failure = "tk:exception:"
)

// named is the form in which Tika tells its version.
var named = regexp.MustCompile(`^Apache Tika ([0-9][0-9A-Za-z.-]{0,31})\s*$`)

// Texts reads texts.
type Texts struct {
	program *program.Program
}

// Open returns the program that the settings of a unit name. While it does not work, the health of the
// unit says why.
func Open(base *unit.Base) *Texts {
	made := &Texts{program: program.Open(base, "k09-extraction")}
	made.program.Watch(base, func(ctx context.Context) error {
		_, err := made.generator(ctx)
		return err
	})
	return made
}

// Read returns the text of a content with everything that is packed into it. What cannot be read of it
// is missing, and the text says so. A content without any readable part is an error.
func (t *Texts) Read(ctx context.Context, content []byte, mediaType string) (*derivation.Text, error) {
	generator, err := t.generator(ctx)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		return &derivation.Text{Generator: generator, Complete: true}, nil
	}
	if _, _, err := mime.ParseMediaType(mediaType); err != nil {
		mediaType = "application/octet-stream"
	}
	answer, err := t.program.Call(ctx, program.Request{
		Method: http.MethodPut, Path: "/rmeta/xml", Body: content, Time: timeout,
		Header: map[string]string{"Content-Type": mediaType, "Accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	if answer.Status != http.StatusOK {
		return nil, t.refused(ctx, answer)
	}
	var parts []part
	if err := json.Unmarshal(answer.Body, &parts); err != nil || len(parts) == 0 {
		return nil, t.program.Unusable(errors.Join(errors.New("an answer without parts"), err))
	}
	return assemble(parts, generator)
}

// generator returns the version of the program and of the cutting. Every derivative names them.
func (t *Texts) generator(ctx context.Context) (string, error) {
	answer, err := t.program.Call(ctx, program.Request{Method: http.MethodGet, Path: "/version", Time: timeout})
	if err != nil {
		return "", err
	}
	found := named.FindSubmatch(answer.Body)
	if answer.Status != http.StatusOK || found == nil {
		return "", t.program.Refused(ctx, answer.Status, "no version")
	}
	return "tika/" + string(found[1]) + "+" + cutting, nil
}

// refused says what a status of the program means. The first ones concern the content and would come
// again. When the process ended that was reading, the content is a likely reason but not the only one, so
// the attempt counts.
func (t *Texts) refused(ctx context.Context, answer *program.Answer) error {
	switch answer.Status {
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return fmt.Errorf("status %d: %w", answer.Status, derivation.ErrUnreadable)
	}
	var ended struct {
		// Status is a word here. The companion before the program answers with a number.
		Status string `json:"status"`
	}
	if err := json.Unmarshal(answer.Body, &ended); err == nil && ended.Status != "" {
		return t.program.Unusable(fmt.Errorf("status %d, %.40q", answer.Status, ended.Status))
	}
	return t.program.Refused(ctx, answer.Status, "without a reason")
}

// part has the metadata of the item or of a document in it, and its text.
type part map[string]any

// value returns a value of the metadata; of several the first.
func (p part) value(name string) string {
	switch found := p[name].(type) {
	case string:
		return found
	case []any:
		if len(found) > 0 {
			first, _ := found[0].(string)
			return first
		}
	}
	return ""
}

// name returns the name of the part within the item, or nothing for the item itself.
func (p part) name() string {
	path := strings.TrimPrefix(p.value("tk:embedded-resource-path"), "/")
	return strings.Join(strings.Fields(path), " ")
}

// failed reports whether something of the part could not be read, or was too much.
func (p part) failed() bool {
	for name := range p {
		if strings.HasPrefix(name, failure) && p.value(name) != "false" {
			return true
		}
	}
	return false
}

// assemble makes one text of all parts.
func assemble(parts []part, generator string) (*derivation.Text, error) {
	text := &derivation.Text{Generator: generator, Complete: true}
	for _, each := range parts {
		blocks, whole := read(each.value("tk:content"), each.name())
		text.Blocks = append(text.Blocks, blocks...)
		text.Complete = text.Complete && whole && !each.failed()
	}
	if len(text.Blocks) == 0 && !text.Complete {
		return nil, fmt.Errorf("no part has text: %w", derivation.ErrUnreadable)
	}
	return text, nil
}
