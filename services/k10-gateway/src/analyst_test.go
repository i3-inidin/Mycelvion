// The program that finds personal data as the tests of the gateway need it.

package main

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// canaries are the personal data in the texts of the tests, with the names that the program gives them. No
// provider may ever see one of them.
var canaries = map[string]string{
	"Anna Schmidt": "PERSON", "anna@example.org": "EMAIL_ADDRESS", "+372 5555 0100": "PHONE_NUMBER",
	"DE89 3704 0044 0532 0130 00": "IBAN_CODE", "Main Street 5": "ADDRESS", "C01X00T47": "PASSPORT",
}

// letter has all canaries, and hidden is what a provider may see of it.
const (
	letter = "你好, Anna Schmidt (anna@example.org, +372 5555 0100) of Main Street 5 has passport C01X00T47 " +
		"and pays from DE89 3704 0044 0532 0130 00."
	hidden = "你好, <PERSON_1> (<EMAIL_1>, <PHONE_1>) of <ADDRESS_1> has passport <ID_1> and pays from <IBAN_1>."
)

// analyst stands in for the Presidio analyzer. It finds nothing but the canaries.
type analyst struct {
	mu   sync.Mutex
	away bool
	seen []string
}

// start returns the address of the program.
func (a *analyst) start(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(a)
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// leave lets the program fail, or work again.
func (a *analyst) leave(away bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.away = away
}

// texts returns how many texts the program has got.
func (a *analyst) texts() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.seen)
}

// place is a finding, in characters.
type place struct {
	Kind  string `json:"entity_type"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// ServeHTTP answers like the program.
func (a *analyst) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.away {
		http.Error(w, `{"error":"away"}`, http.StatusInternalServerError)
		return
	}
	var answer any = []string{"PERSON", "EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE", "ADDRESS", "PASSPORT"}
	if r.URL.Path == "/analyze" {
		var asked struct {
			Text []string `json:"text"`
		}
		if err := json.UnmarshalRead(r.Body, &asked); err != nil {
			http.Error(w, "no question", http.StatusInternalServerError)
			return
		}
		found := make([][]place, len(asked.Text))
		for index, text := range asked.Text {
			found[index] = find(text)
		}
		a.seen, answer = append(a.seen, asked.Text...), found
	}
	_ = json.MarshalWrite(w, answer)
}

// find returns the places of the canaries in a text.
func find(text string) []place {
	var found []place
	for canary, kind := range canaries {
		for from := 0; ; {
			start := strings.Index(text[from:], canary)
			if start < 0 {
				break
			}
			start += from
			from = start + len(canary)
			first := utf8.RuneCountInString(text[:start])
			found = append(found, place{kind, first, first + utf8.RuneCountInString(canary)})
		}
	}
	return found
}
