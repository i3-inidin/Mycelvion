// The stage of the tests: conversations in a real database, with keys of a stand-in for K18.

package postgres_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

var (
	anna = conversations.Owner{Person: "p-anna", Area: "default"}
	ben  = conversations.Owner{Person: "p-ben", Area: "default"}
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a store with what is around it.
type stage struct {
	*postgres.Store

	t        *testing.T
	ctx      context.Context
	kernel   *trusttest.Kernel
	vault    *trusttest.Vault
	database *store.Store
	told     told
}

// told has the answers that were announced, and those that were rated. With a fault nothing can be.
type told struct {
	fault error

	mu      sync.Mutex
	answers []wire.ID
	ratings []rating.Rating
}

func (a *told) Delivered(_ context.Context, _ pgx.Tx, turn conversations.Turn, _ conversations.Notice) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fault != nil {
		return a.fault
	}
	a.answers = append(a.answers, turn.Answer.ID)
	return nil
}

func (a *told) Rated(_ context.Context, _ pgx.Tx, given rating.Rating) error {
	a.ratings = append(a.ratings, given)
	return a.fault
}

// open returns a store whose conversations take three questions.
func open(t *testing.T) *stage {
	t.Helper()
	kernel := trusttest.New(t)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made := &stage{t: t, ctx: servicetest.Run(t), kernel: kernel, vault: kernel.Vault}
	made.database = storetest.Open(t, kernel.Installation, steps)
	made.Store = postgres.New(made.database, made.keys(), &made.told, 3)
	return made
}

// keys returns the access to K18.
func (s *stage) keys() *keys.Service {
	return keys.NewService(s.kernel.Client("k05", keys.Provider(s.vault.Address), nil), api.Catalogue)
}

// answer returns an answer with one claim about a statement.
func answer(question string) answers.Answer {
	cited := answers.Citation{
		Passage: wire.NewID(), Original: wire.NewID(), Title: "Travel policy", Status: answers.Reviewed, Route: "index",
		Quote: "Whoever travels takes the train.",
	}
	return answers.Answer{
		ID: wire.NewID(), Question: question, Asked: wire.Now(), Outcome: answers.Answered, MadeByAI: true,
		Status: answers.Reviewed, Memory: answers.None, Complete: answers.Complete,
		Evidence: wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))},
		Claims: []answers.Claim{{
			Text: "Trains come first.", Status: answers.Reviewed, Citations: []answers.Citation{cited},
		}},
	}
}

// ask puts a question into a conversation, or into a new one, and keeps its answer.
func (s *stage) ask(owner conversations.Owner, id wire.ID, question string) (wire.ID, answers.Answer) {
	s.t.Helper()
	dialogue, err := s.take(owner, id)
	if err != nil {
		s.t.Fatal(err)
	}
	turn := conversations.Turn{Run: wire.NewID(), Class: "internal", Answer: answer(question)}
	if err := dialogue.Keep(s.ctx, turn, conversations.Notice{}); err != nil {
		s.t.Fatal(err)
	}
	return dialogue.Conversation().ID, turn.Answer
}

// take takes a question of a conversation, or of a new one.
func (s *stage) take(owner conversations.Owner, id wire.ID) (conversations.Dialogue, error) {
	if id == "" {
		return s.Begin(s.ctx, owner, "web", "de")
	}
	return s.Continue(s.ctx, owner, id)
}

// questions returns what was asked in a conversation, in its order.
func (s *stage) questions(owner conversations.Owner, id wire.ID) []string {
	s.t.Helper()
	_, turns, err := s.Read(s.ctx, owner, id)
	if err != nil {
		s.t.Fatal(err)
	}
	return asked(turns)
}

// asked returns the questions of turns.
func asked(turns []conversations.Turn) []string {
	var questions []string
	for _, turn := range turns {
		questions = append(questions, turn.Answer.Question)
	}
	return questions
}

// execute changes the database beside the store.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// count returns a number from the database.
func (s *stage) count(statement string, arguments ...any) (found int) {
	s.t.Helper()
	err := s.database.Read(s.ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(s.ctx, statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// readable reports whether one of the words is in the database as anybody can read it.
func (s *stage) readable(words ...string) bool {
	s.t.Helper()
	var rows []string
	err := s.database.Read(s.ctx, func(tx pgx.Tx) error {
		found, err := tx.Query(s.ctx, `SELECT conversation::text || encode(title, 'escape') FROM conversation
UNION ALL SELECT turn::text || encode(content, 'escape') FROM turn`)
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(found, pgx.RowTo[string])
		return err
	})
	if err != nil || len(rows) == 0 {
		s.t.Fatalf("nothing to look through: %v", err)
	}
	return slices.ContainsFunc(rows, func(row string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(row, word) })
	})
}
