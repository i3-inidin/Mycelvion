// The error catalogue of a component (ADR-0042, 2; contracts/error-catalogue.schema.yaml).

package problem

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Reaction is what a caller does with an error; each code names exactly one (ADR-0042, 4).
type Reaction string

// The predefined reactions. There is no other, and none of them invents a result.
const (
	Abort    Reaction = "abort"
	Halt     Reaction = "halt"
	WaitOnce Reaction = "wait_once"
	Queue    Reaction = "queue"
	Person   Reaction = "person"
)

// unexpected is the shared reason for an error nobody named; every catalogue has it.
const unexpected = "internal.unexpected"

//go:embed generated/errors.reasons.v1.json
var reasons []byte

// Entry describes one error code of a component.
type Entry struct {
	Code          string   `json:"code"`
	Status        int      `json:"status"`
	Title         string   `json:"title"`
	Retryable     bool     `json:"retryable"`
	Reaction      Reaction `json:"reaction"`
	WaitMillis    int      `json:"wait_ms"`
	PersonMessage string   `json:"person_message"`
	AdminMessage  string   `json:"admin_message"`
	Alert         string   `json:"alert"`
	// Evidence says that the reason goes into the evidence chain before the answer leaves.
	Evidence bool `json:"evidence"`
}

// Wait returns how long to wait before the single repeat of a wait_once error.
func (e Entry) Wait() time.Duration {
	return time.Duration(e.WaitMillis) * time.Millisecond
}

// Catalogue holds the codes one component can return.
type Catalogue struct {
	component string
	entries   map[string]Entry
}

// Load reads a generated error catalogue (tools/contracts/generate.py). The component is its number,
// e.g. k13.
func Load(component string, generated []byte) (*Catalogue, error) {
	return load(component, component+".errors.v1", generated)
}

// Shared returns a catalogue with only the reasons that every component has: for programs without
// errors of their own, and for tests. The component is its number, e.g. k09.
func Shared(component string) *Catalogue {
	catalogue, err := load(component, "errors.reasons.v1", reasons)
	if err != nil {
		panic(err)
	}
	return catalogue
}

// load reads the errors of a contract as the catalogue of a component.
func load(component, contract string, generated []byte) (*Catalogue, error) {
	var document struct {
		Contract string  `json:"contract"`
		Errors   []Entry `json:"errors"`
	}
	if err := json.Unmarshal(generated, &document); err != nil {
		return nil, fmt.Errorf("read error catalogue of %s: %w", component, err)
	}
	if document.Contract != contract {
		return nil, fmt.Errorf("error catalogue %q does not belong to %s", document.Contract, component)
	}
	entries := make(map[string]Entry, len(document.Errors))
	for _, entry := range document.Errors {
		entries[entry.Code] = entry
	}
	if _, found := entries[unexpected]; !found {
		return nil, errors.New("error catalogue lacks the shared reasons")
	}
	return &Catalogue{component: component, entries: entries}, nil
}

// MustLoad is Load for a catalogue embedded in the program; a broken one is a build error.
func MustLoad(component string, generated []byte) *Catalogue {
	catalogue, err := Load(component, generated)
	if err != nil {
		panic(err)
	}
	return catalogue
}

// Component returns the number of the component the catalogue belongs to.
func (c *Catalogue) Component() string {
	return c.component
}

// Entry returns the description of a code, given with or without the component's number.
func (c *Catalogue) Entry(code string) (Entry, bool) {
	entry, found := c.entries[strings.TrimPrefix(code, c.component+".")]
	return entry, found
}

// Entries returns all codes of the component, including the shared reasons.
func (c *Catalogue) Entries() []Entry {
	all := make([]Entry, 0, len(c.entries))
	for _, entry := range c.entries {
		all = append(all, entry)
	}
	return all
}

// New creates a problem for a code of the catalogue, given as <class>.<reason>. A code that is not
// in the catalogue is a programming error; it becomes internal.unexpected and names the code in the
// cause, so it shows up in logs and alerts instead of leaving the component.
func (c *Catalogue) New(code string, options ...Option) *Problem {
	entry, found := c.entries[code]
	if !found {
		entry = c.entries[unexpected]
	}
	class, _, _ := strings.Cut(entry.Code, ".")
	created := &Problem{
		Type:       "urn:mycelvion:problem:" + class,
		Title:      entry.Title,
		Status:     entry.Status,
		Code:       c.component + "." + entry.Code,
		Class:      Class(class),
		Retryable:  entry.Retryable,
		RetryAfter: entry.Wait(),
	}
	for _, option := range options {
		option(created)
	}
	if !found {
		created.cause = errors.Join(fmt.Errorf("code %q is not in the catalogue", code), created.cause)
	}
	return created
}

// From turns any error into a problem of this component. A problem that already belongs to the
// component stays as it is; every other error becomes internal.unexpected with its cause.
func (c *Catalogue) From(err error) *Problem {
	if known, found := As(err); found && strings.HasPrefix(known.Code, c.component+".") {
		return known
	}
	return c.New(unexpected, WithCause(err))
}
