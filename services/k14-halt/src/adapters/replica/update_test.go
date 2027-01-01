// The update of a cluster from the version before the halts had revisions (K14 LLD 3.8).

package replica

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/hashicorp/raft"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The commands and a snapshot in the form of k14.halt.v1 0.7. The snapshot is the book after all commands but the
// last one. Neither changes any more: a later version has to read them too.
var (
	//go:embed testdata/log-0.7.jsonl
	oldLog string
	//go:embed testdata/snapshot-0.7.json
	oldSnapshot []byte
)

// The halts of the old cluster: the one of a tool has come back from its observation, for the release of the one of
// the installation a first person has agreed, and the last one has brought the first one back.
const (
	cameBack  wire.ID = "019b2000-0000-7000-8000-000000000001"
	agreedTo  wire.ID = "019b2000-0000-7000-8000-000000000002"
	broughtIt wire.ID = "019b2000-0000-7000-8000-000000000003"
)

// oldTerm is the term in which everything of the old cluster was decided.
const oldTerm = 1

// Two nodes go on with the log of the version before, and the third one with its snapshot and the rest
// from the others. All have the same halts afterwards, with the same revisions, and a person can release one.
func TestUpdateFromBeforeRevisions(t *testing.T) {
	c := newCluster(t, "1", "2", "3")
	entries := c.oldEntries()
	for _, name := range []string{"1", "2"} {
		c.leave(name, func(opened *files) error { return opened.log.StoreLogs(entries) })
	}
	c.leave("3", func(opened *files) error { return c.keepOldSnapshot(opened, entries[len(entries)-2].Index) })
	for _, name := range c.names {
		c.start(name, Form{})
	}
	c.vouched(c.names...)

	// Nobody has agreed to the release of the installation as a second person in time, which is a change as well.
	c.revisions(map[wire.ID]int{cameBack: 3, agreedTo: 4, broughtIt: 1})
	release := halts.Approve{
		Halt: cameBack, Revision: 1, Minutes: 15, Cause: cause(), Statement: []byte(`{}`),
		Approval: halts.Approval{Author: halts.Rule, Justification: "all is corrected", Approved: wire.Now()},
	}
	outcome, err := c.nodes["3"].Propose(t.Context(), halts.Command{Approve: &release})
	if err != nil || outcome.Fault != halts.Changed {
		t.Errorf("a release from before the halt came back: %+v, %v", outcome, err)
	}
	release.Revision = 3
	if halt := c.propose("3", halts.Command{Approve: &release}); halt.State != halts.Observation {
		t.Errorf("halt %+v", halt)
	}
	c.revisions(map[wire.ID]int{cameBack: 4, agreedTo: 4, broughtIt: 1})
}

// The snapshot is the book to which the commands lead, so the test of the update compares like with like.
func TestOldSnapshotFitsTheLog(t *testing.T) {
	c := newCluster(t, "1", "2", "3")
	entries := c.oldEntries()
	m := newMachine()
	for _, entry := range entries[1 : len(entries)-1] { // the first one is for raft
		result, understood := m.Apply(entry).(applied)
		if !understood || result.Outcome.Fault != "" {
			t.Fatalf("command %d: %+v", entry.Index, result)
		}
	}
	replayed := image{m.position, m.book}
	var kept image
	if err := json.Unmarshal(oldSnapshot, &kept, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	for _, each := range []*image{&replayed, &kept} {
		for _, record := range each.Book.Records {
			record.Halt = lasting(record.Halt)
		}
	}
	if want, found := c.encode(&kept), c.encode(&replayed); found != want {
		t.Errorf("the commands lead to\n%s\nand the snapshot says\n%s", found, want)
	}
}

// oldEntries returns the log of the old cluster. Its first entry names the nodes.
func (c *cluster) oldEntries() []*raft.Log {
	entries := []*raft.Log{{
		Index: 1, Term: oldTerm, Type: raft.LogConfiguration, Data: raft.EncodeConfiguration(c.servers()),
	}}
	for line := range strings.Lines(oldLog) {
		next := entries[len(entries)-1].Index + 1
		entries = append(entries, &raft.Log{Index: next, Term: oldTerm, Type: raft.LogCommand, Data: []byte(line)})
	}
	return entries
}

// servers are the nodes as raft names them.
func (c *cluster) servers() raft.Configuration {
	var all raft.Configuration
	for _, name := range c.names {
		all.Servers = append(all.Servers, raft.Server{ID: raft.ServerID(name), Address: raft.ServerAddress(name)})
	}
	return all
}

// leave fills the volume of a node as the version before has left it.
func (c *cluster) leave(name string, fill func(opened *files) error) {
	c.Helper()
	opened, err := openFiles(c.files(name), raftLog(slog.New(slog.NewTextHandler(c.log, nil))))
	if err != nil {
		c.Fatal(err)
	}
	err = errors.Join(
		opened.keepMember(member{name, "first-start-of-3-20261215t100000z"}),
		opened.log.SetUint64([]byte("CurrentTerm"), oldTerm), // the name that raft gives it
		fill(opened), opened.close(),
	)
	if err != nil {
		c.Fatal(err)
	}
}

// keepOldSnapshot writes the old snapshot, which ends at a place of the log.
func (c *cluster) keepOldSnapshot(opened *files, position uint64) error {
	_, transport := raft.NewInmemTransport("") // it only writes the addresses
	sink, err := opened.snapshots.Create(1, position, oldTerm, c.servers(), 1, transport)
	if err != nil {
		return err
	}
	return snapshot(oldSnapshot).Persist(sink)
}

// revisions waits until every node has the halts with these revisions, and checks that the nodes agree about
// everything else.
func (c *cluster) revisions(want map[wire.ID]int) {
	c.Helper()
	first := ""
	for _, name := range c.names {
		var found []halts.Halt
		c.eventually("node "+name+" has the revisions", func() bool {
			err := c.nodes[name].Look(func(book *halts.Book) { found = book.Halts("", len(want)+1) })
			if err != nil || len(found) != len(want) {
				return false
			}
			for _, halt := range found {
				if halt.Revision != want[halt.ID] {
					return false
				}
			}
			return true
		})
		for index, halt := range found {
			found[index] = lasting(halt)
		}
		text := c.encode(found)
		if first == "" {
			first = text
		}
		if text != first {
			c.Errorf("node %s has\n%s\nand node %s\n%s", name, text, c.names[0], first)
		}
	}
}

// lasting returns a halt without what may be missing on one of the nodes after the update, because the version
// before did not keep it: since when the halt is in force, and why it came back.
func lasting(halt halts.Halt) halts.Halt {
	halt.Since, halt.Returned = wire.Timestamp{}, nil
	return halt
}

// encode returns the one form of a value.
func (c *cluster) encode(value any) string {
	c.Helper()
	text, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		c.Fatal(err)
	}
	return string(text)
}
