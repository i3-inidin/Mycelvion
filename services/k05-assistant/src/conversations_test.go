// Tests of the operations on conversations, from the request to the evidence chain.

package main

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// conversation is what K01 gets to see.
type conversation struct {
	ID      wire.ID `json:"id"`
	Title   string  `json:"title"`
	Channel string  `json:"channel"`
}

// begin starts a conversation without a question.
func (s *stage) begin(person wire.Pseudonym) wire.ID {
	s.t.Helper()
	var made conversation
	input := client.Input{Body: map[string]string{"channel": "teams", "language": "et"}}
	if status, code := s.call(person, "startConversation", input, &made); status != http.StatusCreated {
		s.t.Fatalf("no conversation begins: %d %s", status, code)
	}
	return made.ID
}

// about returns the input of an operation on a conversation.
func about(id wire.ID) client.Input {
	return client.Input{Path: map[string]string{"conversation": string(id)}}
}

// endings returns what the chain has about the end of conversations, e.g. "destroyed person".
func (s *stage) endings() []string {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries("k05.conversation") {
		var fields struct{ Change, Reason string }
		if err := json.Unmarshal(entry.Fields, &fields, json.MatchCaseInsensitiveNames(true)); err != nil {
			s.t.Fatal(err)
		}
		found = append(found, fields.Change+" "+fields.Reason)
	}
	return found
}

// last returns the last of several texts.
func last(texts []string) string {
	if len(texts) == 0 {
		return ""
	}
	return texts[len(texts)-1]
}

func TestAPersonHasConversations(t *testing.T) {
	t.Parallel()
	stage := start(t)
	first, second := stage.begin(anna), stage.begin(anna)
	stage.begin(ben)
	var listed []conversation
	if _, code := stage.call(anna, "listConversations", client.Input{}, &listed); code != "" {
		t.Fatal(code)
	}
	if len(listed) != 2 || listed[0].ID != second || listed[1].ID != first || listed[0].Channel != "teams" {
		t.Errorf("the list is %+v", listed)
	}
	if status, _ := stage.call(anna, "getConversation", about(first), nil); status != http.StatusOK {
		t.Errorf("the own conversation gives %d", status)
	}
	if _, code := stage.call(ben, "getConversation", about(first), nil); code != "invalid.not_found" {
		t.Errorf("the conversation of somebody else gives %q", code)
	}
	if _, code := stage.call(ben, "deleteConversation", about(first), nil); code != "invalid.not_found" {
		t.Errorf("deleting the conversation of somebody else gives %q", code)
	}
}

func TestADeletedConversationIsGoneWithItsKey(t *testing.T) {
	t.Parallel()
	stage := start(t)
	id := stage.begin(anna)
	if status, code := stage.call(anna, "deleteConversation", about(id), nil); status != http.StatusNoContent {
		t.Fatalf("deleting gives %d %s", status, code)
	}
	if left := stage.count("SELECT count(*) FROM conversation"); left != 0 {
		t.Errorf("%d conversations are left", left)
	}
	entry := stage.Chain.Only(t, "k05.conversation")
	if entry.Principal != anna || last(stage.endings()) != "destroyed person" {
		t.Errorf("the entry is of %s and says %s", entry.Principal, entry.Fields)
	}
	if _, code := stage.call(anna, "deleteConversation", about(id), nil); code != "invalid.not_found" {
		t.Errorf("deleting it twice gives %q", code)
	}
}

func TestALegalHoldKeepsTheContentButNotForThePerson(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.privacy.Hold(anna, "k09", "k05")
	stage.privacy.Hold(ben, "k09")
	held, free := stage.begin(anna), stage.begin(ben)
	if status, _ := stage.call(anna, "deleteConversation", about(held), nil); status != http.StatusAccepted {
		t.Errorf("deleting under a legal hold gives %d", status)
	}
	if status, _ := stage.call(ben, "deleteConversation", about(free), nil); status != http.StatusNoContent {
		t.Errorf("a legal hold on what others have gives %d", status)
	}
	if _, code := stage.call(anna, "getConversation", about(held), nil); code != "invalid.not_found" {
		t.Errorf("the deleted conversation gives %q", code)
	}
	if left := stage.count("SELECT count(*) FROM conversation"); left != 1 {
		t.Errorf("%d conversations are left", left)
	}
	if err := stage.notice("ended conversations"); err != nil {
		t.Errorf("a legal hold is no fault: %v", err)
	}
	stage.hurry()
	stage.privacy.Hold(anna)
	stage.wait("the end of the hold", func() bool { return last(stage.endings()) == "destroyed person" })
	stage.wait("an empty database", func() bool { return stage.count("SELECT count(*) FROM conversation") == 0 })
}

func TestWithoutK17TheContentWaits(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.privacy.Fail("unavailable.not_built")
	id := stage.begin(anna)
	if status, _ := stage.call(anna, "deleteConversation", about(id), nil); status != http.StatusAccepted {
		t.Errorf("deleting gives %d although nobody knows of legal holds", status)
	}
	stage.hurry()
	stage.wait("a notice", func() bool { return stage.notice("ended conversations") != nil })
	if endings := stage.endings(); len(endings) != 1 || endings[0] != "closed person" {
		t.Errorf("the chain says %q", endings)
	}
	stage.privacy.Fail("")
	stage.wait("the destruction", func() bool { return last(stage.endings()) == "destroyed person" })
	stage.wait("the end of the notice", func() bool { return stage.notice("ended conversations") == nil })
}

func TestWithoutEvidenceNothingIsDestroyed(t *testing.T) {
	t.Parallel()
	stage := start(t)
	id := stage.begin(anna)
	stage.Chain.Fail("halted.provider")
	if status, _ := stage.call(anna, "deleteConversation", about(id), nil); status != http.StatusAccepted {
		t.Errorf("deleting gives %d although nobody can prove it", status)
	}
	if left := stage.count("SELECT count(*) FROM conversation"); left != 1 {
		t.Errorf("%d conversations are left", left)
	}
	stage.Chain.Fail("")
	stage.hurry()
	stage.wait("the destruction", func() bool { return last(stage.endings()) == "destroyed person" })
}

func TestARestoredDatabaseGivesNothingBack(t *testing.T) {
	t.Parallel()
	restoreWith(t, func(*trusttest.Chain) {})
}

func TestALossOfTheChainGivesNothingBackEither(t *testing.T) {
	t.Parallel()
	restoreWith(t, func(chain *trusttest.Chain) { chain.Lose(len(chain.Entries(""))) })
}

// restoreWith puts back a database from before conversations have ended, after something has happened to the
// evidence chain.
func restoreWith(t *testing.T, happens func(chain *trusttest.Chain)) {
	t.Helper()
	stage := start(t)
	stage.privacy.Hold(ben, "k05")
	gone, held, kept := stage.begin(anna), stage.begin(ben), stage.begin(anna)
	stage.execute("CREATE TABLE backup AS SELECT * FROM conversation")
	stage.call(anna, "deleteConversation", about(gone), nil)
	stage.call(ben, "deleteConversation", about(held), nil)
	happens(stage.Chain)
	stage.restart("DELETE FROM conversation", "INSERT INTO conversation SELECT * FROM backup",
		"UPDATE replay SET known = known - interval '1 hour'")
	if !slices.Contains(stage.unit.Log.Messages(), "the database had conversations that have ended") {
		t.Error("nobody learns that the database was restored")
	}
	for id, person := range map[wire.ID]wire.Pseudonym{gone: anna, held: ben} {
		if _, code := stage.call(person, "getConversation", about(id), nil); code != "invalid.not_found" {
			t.Errorf("the deleted conversation gives %q", code)
		}
	}
	if status, _ := stage.call(anna, "getConversation", about(kept), nil); status != http.StatusOK {
		t.Errorf("the kept conversation gives %d", status)
	}
	if left := stage.count("SELECT count(*) FROM conversation"); left != 2 {
		t.Errorf("%d conversations are left", left)
	}
}
