// Stand-in for K13: an evidence chain in memory that takes only what the real one would take.

package trusttest

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k13.errors.v1.json
var errorsOfK13 []byte

// Chain is an evidence chain in memory.
type Chain struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	// tree is the epoch that takes entries, past are those that have ended.
	tree
	past []tree
	// places holds the entry of every key a component has used in this epoch.
	places map[string]int
	// others are the versions of types that Accept has added.
	others  map[otherVersion]bool
	prove   Proof
	failure string
	// began is the beginning that Begin has set.
	began time.Time
	// left is after how many entries next becomes the failure; an empty next means never.
	left int
	next string
}

// otherVersion is a version of a type that the catalogue does not have.
type otherVersion struct {
	kind   string
	number int
}

// tree has the entries of an epoch, with the time and the leaf of each.
type tree struct {
	entries []Entry
	times   []wire.Timestamp
	leaves  []wire.Hash
}

// Entry is an entry as a test finds it in the chain.
type Entry struct {
	// Source is the workload that wrote the entry, by its certificate. A reader gets the whole name.
	Source string
	// Area comes from the forwarded token.
	Area    wire.Area
	Purpose string
	Run     wire.ID
	Type    string `json:"type"`
	Version int    `json:"version"`
	// Principal and Actor come from the forwarded token, or from K02 and K14 themselves.
	Principal wire.Pseudonym `json:"principal"`
	Actor     wire.Pseudonym `json:"actor"`
	Fields    jsontext.Value `json:"fields"`
	Persons   []Person       `json:"persons"`
}

// Person is a personal part of an entry; the real K13 encrypts it.
type Person struct {
	Pseudonym wire.Pseudonym `json:"pseudonym"`
	Fields    jsontext.Value `json:"fields"`
}

// startChain starts the stand-in.
func startChain(kernel *Kernel) *Chain {
	kernel.t.Helper()
	chain := &Chain{catalogue: problem.MustLoad("k13", errorsOfK13), places: map[string]int{}}
	chain.others = map[otherVersion]bool{}
	chain.Address = kernel.serve("k13", evidence.Contract, server.Handlers{
		"writeEntry": chain.writeEntry, "writeBatch": chain.writeBatch, "health": chain.health,
		"searchEntries": chain.searchEntries, "getEntry": chain.getEntry, "inclusionProof": chain.inclusionProof,
		"getBeginning": chain.getBeginning,
	})
	return chain
}

// Fail lets every write fail with a reason such as halted.provider or halted.log, and the chain says that it is
// halted; an empty reason ends that.
func (c *Chain) Fail(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failure, c.next = reason, ""
}

// FailAfter lets every write fail like Fail, but only once the chain has taken a number of entries more. A batch in
// which the number is reached is still taken as a whole.
func (c *Chain) FailAfter(entries int, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.left, c.next = entries, reason
}

// Accept lets the chain take entries of a type in another version than that of the catalogue, whatever their fields
// say. It is for tests of an entry that waits while its component is updated.
func (c *Chain) Accept(kind string, version int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.others[otherVersion{kind, version}] = true
}

// Aged is a statement that gives every entry in the outbox of a component version 1, as if it had waited there since
// an earlier release. The version is before the fields, so nothing that they say is changed.
const Aged = `UPDATE outbox SET content = convert_to(regexp_replace(convert_from(content, 'UTF8'),
  '^(\{("type":"[^"]*",)?"version":)[0-9]+', '\11'), 'UTF8')`

// Lose begins a new epoch after a loss: the chain has only the first entries, and the next one is the first of
// another tree (K13 LLD 6.1). The entry of K13 about it is missing here.
func (c *Chain) Lose(left int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.past = append(c.past, tree{c.entries[:left], c.times[:left], c.leaves[:left]})
	c.tree, c.places = tree{}, map[string]int{}
}

// Entries returns the entries of a type in this epoch in their order; an empty type means all.
func (c *Chain) Entries(kind string) []Entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(c.entries), func(entry Entry) bool {
		return kind != "" && entry.Type != kind
	})
}

// Only returns the single entry of a type and fails the test when there are more or none.
func (c *Chain) Only(t *testing.T, kind string) Entry {
	t.Helper()
	found := c.Entries(kind)
	if len(found) != 1 {
		t.Fatalf("%d entries of type %s, expected one", len(found), kind)
	}
	return found[0]
}

// Forge keeps an entry that the real K13 would refuse, such as one of a unit that does not write its type. It is
// for tests of what a reader does with it.
func (c *Chain) Forge(t *testing.T, entry Entry) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.keep(entry); err != nil {
		t.Fatal(err)
	}
}

// health says whether the chain takes entries.
func (c *Chain) health(context.Context, *server.Request) (*server.Answer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	acceptor := "ready"
	if c.failure != "" {
		acceptor = "halted"
	}
	return server.JSON(http.StatusOK, map[string]any{
		"acceptor": acceptor, "log": "ready", "last_checkpoint": wire.Now(), "size": len(c.entries),
	}), nil
}

// writeEntry takes one entry.
func (c *Chain) writeEntry(_ context.Context, request *server.Request) (*server.Answer, error) {
	var entry Entry
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	accepted, err := c.add(request, []string{request.Header.Get("Idempotency-Key")}, []Entry{entry})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, accepted[0]), nil
}

// writeBatch takes several entries, all or none.
func (c *Chain) writeBatch(_ context.Context, request *server.Request) (*server.Answer, error) {
	var batch struct {
		Entries []struct {
			Key   string `json:"idempotency_key"`
			Entry Entry  `json:"entry"`
		} `json:"entries"`
	}
	if err := request.Decode(&batch); err != nil {
		return nil, err
	}
	keys, entries := make([]string, len(batch.Entries)), make([]Entry, len(batch.Entries))
	for index, item := range batch.Entries {
		keys[index], entries[index] = item.Key, item.Entry
	}
	accepted, err := c.add(request, keys, entries)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, map[string]any{"acceptances": accepted}), nil
}

// add checks entries and appends those whose key is new.
func (c *Chain) add(request *server.Request, keys []string, entries []Entry) ([]map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure != "" {
		return nil, c.catalogue.New(c.failure)
	}
	for index := range entries {
		var fault string
		if !c.others[otherVersion{entries[index].Type, entries[index].Version}] {
			fault = check(request.Call.Caller, entries[index])
		}
		if fault == "" {
			fault = attribute(request.Call, &entries[index])
		}
		if fault != "" {
			return nil, c.catalogue.New("invalid.request", problem.WithDetail(fault))
		}
	}
	for index := range entries {
		entries[index].Source = request.Call.Caller
		entries[index].Purpose, entries[index].Run = request.Call.Purpose, request.Call.Run
		place, used := c.places[request.Call.Caller+"/"+keys[index]]
		if used && !reflect.DeepEqual(c.entries[place], entries[index]) {
			return nil, c.catalogue.New("conflict.idempotency")
		}
	}
	accepted := make([]map[string]any, len(entries))
	for index, entry := range entries {
		key := request.Call.Caller + "/" + keys[index]
		if _, used := c.places[key]; !used {
			if err := c.keep(entry); err != nil {
				return nil, c.catalogue.New("internal.unexpected", problem.WithCause(err))
			}
			c.places[key] = len(c.entries) - 1
		}
		place := c.places[key]
		accepted[index] = map[string]any{"sequence": place, "leaf": c.leaves[place], "time": c.times[place]}
	}
	if c.left -= len(entries); c.next != "" && c.left <= 0 {
		c.failure, c.next = c.next, ""
	}
	return accepted, nil
}

// some returns a hash that differs for every number.
func some(number int) wire.Hash {
	return wire.SHA256([]byte(strconv.Itoa(number)))
}

// attribute sets who is behind an entry and returns what is wrong with it, or an empty text: the
// token of the call decides, and only K02 and K14 may name somebody without one.
func attribute(call callctx.Call, entry *Entry) string {
	named := entry.Principal != "" || entry.Actor != ""
	if call.Token == nil {
		if named && !evidence.NamesPeople(call.Caller) {
			return call.Caller + " names a person without that person's token"
		}
		return ""
	}
	principal, actor := call.Token.Subject, call.Token.Acting()
	if named && (entry.Principal != principal || entry.Actor != actor) {
		return "principal and actor differ from the token"
	}
	entry.Principal, entry.Actor, entry.Area = principal, actor, call.Token.Area
	return ""
}

// check returns what is wrong with an entry, or an empty text.
func check(source string, entry Entry) string {
	kind, known := evidence.Types.EvidenceVersion(entry.Type, entry.Version)
	if !known {
		return "unknown type or version"
	}
	if !kind.AllowsWriter(source) {
		return source + " does not write this type"
	}
	if err := kind.CheckFields(entry.Fields); err != nil {
		return err.Error()
	}
	for _, person := range entry.Persons {
		if err := kind.CheckPersonal(person.Fields); err != nil {
			return err.Error()
		}
	}
	return ""
}
