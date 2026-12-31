// Package presidio finds personal data with the Presidio analyzer (K10 LLD 4), a program that is not ours
// and stands behind a companion. It gets the texts in the clear and keeps nothing of them.
package presidio

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
)

// Name is the name in the certificate of the program.
const Name = "k10-masking"

const (
	// watchPause lies between two looks at what the program can do.
	watchPause = 15 * time.Second
	// askTime bounds one request. The program can have others to read first, so a late answer does not mean
	// that it is out of order.
	askTime = 30 * time.Second
	// againTime bounds the look of a call whether a program that was out of order works again.
	againTime = 5 * time.Second
)

// kinds are the placeholders of what the program must be able to find in every language. The name of an
// address is that of a recogniser of ours. A program that has lost its configuration does not know it,
// and one without a model for a language finds no persons there.
var kinds = map[string]string{
	"PERSON": "PERSON", "EMAIL_ADDRESS": "EMAIL", "PHONE_NUMBER": "PHONE", "IBAN_CODE": "IBAN", "ADDRESS": "ADDRESS",
}

// other is the placeholder of everything else that the program finds, e.g. the number of an identity
// card.
const other = "ID"

var errMisfit = errors.New("an answer that does not fit the texts")

// Analyzer implements masking.Finder.
type Analyzer struct {
	address   string
	languages []string
	calls     *http.Client
	log       *slog.Logger
	taken     telemetry.Timer

	mu    sync.Mutex
	fault error
}

// Open returns the analyzer at an address, for texts in the given languages. While it cannot find
// everything in each of them, the health of the unit says why, and nothing can be masked.
func Open(base *unit.Base, address string, languages []string) *Analyzer {
	made := &Analyzer{
		address: address, languages: languages, log: base.Log, fault: errors.New("nobody has asked it yet"),
		taken: base.Telemetry.Timer("masking.duration", telemetry.Outcome),
		calls: &http.Client{
			Transport:     base.Identity.Transport(Name),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	base.Health.AddNotice("masking", made.state)
	base.Go("watch over the masking", made.watch)
	return made
}

// state returns what is wrong with the program, or nothing.
func (a *Analyzer) state() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fault
}

// keep notes what is wrong and returns it. That a call has ended says nothing about the program.
func (a *Analyzer) keep(call context.Context, fault error) error {
	if call.Err() != nil {
		return fault
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fault = fault
	return fault
}

// watch looks at the program again and again.
func (a *Analyzer) watch(ctx context.Context) error {
	for {
		_ = a.look(ctx, askTime)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(watchPause):
		}
	}
}

// look finds out within a time whether the program can find everything in every language.
func (a *Analyzer) look(ctx context.Context, limit time.Duration) error {
	bounded, end := context.WithTimeout(ctx, limit)
	defer end()
	for _, language := range a.languages {
		var able []string
		path := "/supportedentities?" + url.Values{"language": {language}}.Encode()
		if err := a.ask(bounded, http.MethodGet, path, nil, &able); err != nil {
			return a.keep(ctx, fmt.Errorf("language %s: %w", language, err))
		}
		for kind := range kinds {
			if !slices.Contains(able, kind) {
				return a.keep(ctx, fmt.Errorf("language %s: the program does not find %s", language, kind))
			}
		}
	}
	return a.keep(ctx, nil)
}

// Find implements masking.Finder. A text can have several languages, so the program looks for all of them.
func (a *Analyzer) Find(ctx context.Context, texts []string) ([][]masking.Finding, error) {
	began := time.Now()
	found, err := a.find(ctx, texts)
	outcome := "masked"
	if err != nil {
		outcome = "failed"
		a.log.WarnContext(ctx, "personal data cannot be masked", "provider", Name, "error", err)
	}
	a.taken.Record(time.Since(began), outcome)
	return found, err
}

func (a *Analyzer) find(ctx context.Context, texts []string) ([][]masking.Finding, error) {
	if a.state() != nil {
		if err := a.look(ctx, againTime); err != nil {
			return nil, err
		}
	}
	found := make([][]masking.Finding, len(texts))
	for _, batch := range batches(split(texts)) {
		for _, language := range a.languages {
			if err := a.analyze(ctx, language, batch, found); err != nil {
				return nil, a.keep(ctx, fmt.Errorf("language %s: %w", language, err))
			}
		}
	}
	return found, nil
}

// question is what the program gets, and finding one of its answers. It counts characters.
type (
	question struct {
		Text     []string `json:"text"`
		Language string   `json:"language"`
	}
	finding struct {
		Kind  string `json:"entity_type"`
		Start int    `json:"start"`
		End   int    `json:"end"`
	}
)

// analyze adds what the program finds in some pieces to the findings of their texts.
func (a *Analyzer) analyze(
	ctx context.Context, language string, batch []piece, found [][]masking.Finding,
) error {
	asked := question{Text: make([]string, len(batch)), Language: language}
	for index, each := range batch {
		asked.Text[index] = each.text
	}
	ctx, end := context.WithTimeout(ctx, askTime)
	defer end()
	var answers [][]finding
	if err := a.ask(ctx, http.MethodPost, "/analyze", asked, &answers); err != nil {
		return err
	}
	if len(answers) != len(batch) {
		return errMisfit
	}
	for index, each := range batch {
		places := each.places()
		for _, one := range answers[index] {
			if one.Start < 0 || one.Start >= one.End || one.End >= len(places) {
				return errMisfit
			}
			kind, known := kinds[one.Kind]
			if !known {
				kind = other
			}
			found[each.of] = append(found[each.of], masking.Finding{
				Start: places[one.Start], End: places[one.End], Kind: kind,
			})
		}
	}
	return nil
}
