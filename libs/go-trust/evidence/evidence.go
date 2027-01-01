// Package evidence writes entries into the evidence chain of K13 (K13 LLD 2 and 3; contracts
// k13.evidence.v1 and k13.event-types.v1). An entry counts only when K13 has confirmed it; without
// the confirmation the component halts (I-03). Nothing waits here to be written later.
package evidence

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// timeout is how long a component waits for the confirmation (K13 LLD 3.2).
	timeout = 2 * time.Second
	// maxBatch is the number of entries K13 takes in one call (K13 LLD 3.1).
	maxBatch = 500
)

var (
	//go:embed generated/k13.evidence.v1.json
	evidenceContract []byte
	//go:embed generated/k13.event-types.v1.json
	typesContract []byte

	// Contract is the interface of K13.
	Contract = contract.MustLoad(evidenceContract)
	// Types are the types of entries with their writers and fields.
	Types = contract.MustLoad(typesContract)
)

// Provider describes K13 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k13", Address: address, Contract: Contract, Failure: "halted.evidence", Timeout: timeout,
	}
}

// Entry is an entry to be written. Source, run, purpose and time are set by K13.
type Entry struct {
	// Type is the name in the catalogue, e.g. f.access.
	Type string
	// Key makes a repeat harmless: K13 answers the same key and content with the same entry. The run and the purpose
	// of the call count as content, and so does Version: whoever keeps a key for a later attempt keeps them as well.
	// Without a key the entry is new every time.
	Key string
	// Version is that of the type with which the entry was made. A component that keeps an entry until K13 takes it
	// keeps the version as well: after an update the content is still of the older one, and a repeat has to say the
	// same (K13 LLD 2.2). Zero means the version of this catalogue.
	Version int
	// Fields is encoded as a JSON object with the fields of the type; nil means none.
	Fields any
	// Persons holds the personal parts. K13 encrypts each under a key of its person.
	Persons []Person
	// Principal and Actor are only for K02 and K14, which write without a token of the person; left
	// empty, they are taken from the token in the call. For all others K13 takes them from the
	// forwarded token.
	Principal, Actor wire.Pseudonym
}

// Person is the personal part of an entry for one person.
type Person struct {
	Pseudonym wire.Pseudonym
	Fields    any
}

// Writer writes the entries of one component.
type Writer struct {
	calls     *client.Client
	workload  string
	catalogue *problem.Catalogue
	direct    bool
}

// NewWriter returns the writer of a workload. The client is one for Provider; the catalogue is the
// component's own.
func NewWriter(workload string, calls *client.Client, catalogue *problem.Catalogue) *Writer {
	return &Writer{calls, workload, catalogue, NamesPeople(workload)}
}

// NamesPeople reports whether a workload names the person of an entry itself instead of forwarding a
// token: K02 issues the tokens, and K14 must work when no token can be had (K13 LLD 2.1). It holds
// for every unit of the two components, e.g. k02-directory.
func NamesPeople(workload string) bool {
	component, _, _ := strings.Cut(workload, "-")
	return component == "k02" || component == "k14"
}

// newEntry is an entry as K13 takes it (NewEntry in the contract).
type newEntry struct {
	Type      string         `json:"type"`
	Version   int            `json:"version"`
	Principal wire.Pseudonym `json:"principal,omitzero"`
	Actor     wire.Pseudonym `json:"actor,omitzero"`
	Fields    jsontext.Value `json:"fields"`
	Persons   []newPerson    `json:"persons,omitzero"`
}

// newPerson is a personal part as K13 takes it.
type newPerson struct {
	Pseudonym wire.Pseudonym `json:"pseudonym"`
	Fields    jsontext.Value `json:"fields"`
}

// batchItem is one entry of a batch.
type batchItem struct {
	Key   string   `json:"idempotency_key"`
	Entry newEntry `json:"entry"`
}

// acceptance is K13's confirmation of an entry.
type acceptance struct {
	Sequence uint64    `json:"sequence"`
	Leaf     wire.Hash `json:"leaf"`
}

// Write writes an entry and returns its place in the chain after it is durable. Every error is a
// problem of the component's catalogue, and the component must not take effect then.
func (w *Writer) Write(ctx context.Context, entry Entry) (wire.EvidenceRef, error) {
	prepared, err := w.prepare(ctx, entry)
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	ctx, cancel := w.account(ctx)
	defer cancel()
	var accepted acceptance
	_, err = w.calls.Call(ctx, "writeEntry", client.Input{
		Header: http.Header{"Idempotency-Key": {entry.key()}}, Body: prepared,
	}, &accepted)
	if err != nil {
		return wire.EvidenceRef{}, w.failed("writeEntry", err)
	}
	return wire.EvidenceRef{Sequence: accepted.Sequence, Hash: accepted.Leaf}, nil
}

// WriteAll writes several entries of one run: all or none.
func (w *Writer) WriteAll(ctx context.Context, entries []Entry) ([]wire.EvidenceRef, error) {
	if len(entries) == 0 || len(entries) > maxBatch {
		return nil, w.defect(fmt.Errorf("batch of %d entries", len(entries)))
	}
	items := make([]batchItem, len(entries))
	for index, entry := range entries {
		prepared, err := w.prepare(ctx, entry)
		if err != nil {
			return nil, err
		}
		items[index] = batchItem{entry.key(), prepared}
	}
	ctx, cancel := w.account(ctx)
	defer cancel()
	var answer struct {
		Acceptances []acceptance `json:"acceptances"`
	}
	_, err := w.calls.Call(ctx, "writeBatch", client.Input{Body: map[string]any{"entries": items}}, &answer)
	if err != nil {
		return nil, w.failed("writeBatch", err)
	}
	if len(answer.Acceptances) != len(entries) {
		return nil, w.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k13 confirmed %d of %d entries", len(answer.Acceptances), len(entries))))
	}
	references := make([]wire.EvidenceRef, len(entries))
	for index, accepted := range answer.Acceptances {
		references[index] = wire.EvidenceRef{Sequence: accepted.Sequence, Hash: accepted.Leaf}
	}
	return references, nil
}

// Refused implements server.Recorder: it writes why a call ended without its result.
func (w *Writer) Refused(ctx context.Context, refusal server.Refusal) (wire.EvidenceRef, error) {
	return w.Write(ctx, Entry{Type: "system.refused", Fields: struct {
		Operation string `json:"operation"`
		Caller    string `json:"caller,omitzero"`
		Code      string `json:"code"`
		Origin    string `json:"origin,omitzero"`
	}(refusal)})
}

// key returns the entry's own key or a new one.
func (e Entry) key() string {
	if e.Key != "" {
		return e.Key
	}
	return string(wire.NewID())
}

// account returns the context of the write: K02 and K14 write without the person's token.
func (w *Writer) account(ctx context.Context) (context.Context, context.CancelFunc) {
	if w.direct {
		return callctx.OnOwnAccount(ctx)
	}
	return context.WithCancel(ctx)
}

// prepare encodes an entry and checks it against the catalogue. An entry that does not fit is a
// defect of the writing component, found here and not first in K13. One of another version has waited here since
// another release and was checked by that one. This catalogue does not know it, so only K13 can judge it.
func (w *Writer) prepare(ctx context.Context, entry Entry) (newEntry, error) {
	kind, known := Types.EvidenceType(entry.Type)
	isCurrent := entry.Version == 0 || known && entry.Version == kind.Version
	if isCurrent && (!known || !kind.AllowsWriter(w.workload)) {
		return newEntry{}, w.defect(fmt.Errorf("%s does not write entries of type %q", w.workload, entry.Type))
	}
	version, checkFields, checkPersonal := entry.Version, checkNothing, checkNothing
	if isCurrent {
		version, checkFields, checkPersonal = kind.Version, kind.CheckFields, kind.CheckPersonal
	}
	if call, _ := callctx.From(ctx); w.direct && entry.Principal == "" && call.Token != nil {
		entry.Principal, entry.Actor = call.Token.Subject, call.Token.Acting()
	}
	prepared := newEntry{Type: entry.Type, Version: version, Principal: entry.Principal, Actor: entry.Actor}
	fields, err := encode(entry.Fields, checkFields)
	if err != nil {
		return newEntry{}, w.defect(fmt.Errorf("entry %s: %w", entry.Type, err))
	}
	prepared.Fields = fields
	for _, person := range entry.Persons {
		fields, err := encode(person.Fields, checkPersonal)
		if err != nil {
			return newEntry{}, w.defect(fmt.Errorf("personal part of %s: %w", entry.Type, err))
		}
		prepared.Persons = append(prepared.Persons, newPerson{person.Pseudonym, fields})
	}
	return prepared, nil
}

// checkNothing is the check of fields whose form the catalogue does not have.
func checkNothing([]byte) error { return nil }

// encode returns the canonical JSON form of fields that pass the check.
func encode(fields any, check func([]byte) error) (jsontext.Value, error) {
	if fields == nil {
		fields = struct{}{}
	}
	text, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encode fields: %w", err)
	}
	return text, check(text)
}

// defect reports an error of the writing component itself.
func (w *Writer) defect(err error) error {
	return w.catalogue.New("internal.unexpected", problem.WithCause(err))
}

// failed returns the error of a write. When K13 refuses the component as such, no evidence can be
// written, so this is a halt and not a refusal of the person behind the call.
func (w *Writer) failed(operation string, err error) error {
	received, answered := client.Received(err)
	if answered && received.Class == problem.Forbidden {
		return w.catalogue.New("halted.evidence", problem.Via("k13", operation, received))
	}
	return err
}
