// Tests of the questions to K09, with a stand-in that keeps the contract and fails in every way the
// catalogue of K09 names.

package knowledge_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

const anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"

// start returns the library for a person, and the K09 behind it.
func start(t *testing.T) (*knowledge.Library, *standin.Knowledge) {
	t.Helper()
	kernel := trusttest.New(t)
	stand := standin.StartKnowledge(t, kernel)
	session := kernel.Issuer.Session(callctx.Token{Subject: anna})
	return knowledge.New(kernel.Client("k05", knowledge.Provider(stand.Address), session)), stand
}

// wish is the search of the tests.
var wish = searching.Query{Text: "travel", Spaces: []string{"hr"}, Most: 20, Time: 1500 * time.Millisecond}

func TestASearchFindsOriginalsAndStatements(t *testing.T) {
	library, stand := start(t)
	document, statement := standin.Original("Take the train."), standin.Kept("proven", "Trains are cheap.")
	other := wire.NewID()
	statement.Statement.Relations = []standin.Relation{{Kind: "contradicts", Statement: other}}
	statement.Statement.ValidUntil = wire.At(time.Now().Add(time.Hour))
	stand.Release(document, statement)
	want := searching.Result{Complete: true, Passages: []passages.Passage{
		{
			ID: document.ID, Text: "Take the train.", Original: document.Anchor.Object, Title: document.Title,
			Source: "graph", Link: document.Source.Link, Status: answers.Authoritative,
			Class: "internal", Route: "index",
			Modified: document.Modified, Evidence: document.Evidence,
		},
		{
			ID: statement.ID, Text: "Trains are cheap.", Original: statement.Statement.ID, Title: statement.Title,
			Source: "statement", Statement: true, Status: answers.Proven, Class: "internal", Route: "index",
			Relations: []passages.Relation{{Kind: passages.Contradicts, Statement: other}},
			Modified:  statement.Modified, ValidUntil: statement.Statement.ValidUntil, Evidence: statement.Evidence,
		},
	}}
	if found, err := library.Search(servicetest.Run(t), wish); err != nil || !reflect.DeepEqual(found, want) {
		t.Errorf("found %+v, %v", found, err)
	}
	asked := stand.Searches()[0]
	asked.Purpose = ""
	if want := (standin.Search{
		Subject: anna, Query: "travel", Most: 20, Spaces: []string{"hr"}, Time: 1500,
	}); !reflect.DeepEqual(asked, want) {
		t.Errorf("K09 was asked %+v", asked)
	}
}

func TestMissingSourcesAreNoCompleteResult(t *testing.T) {
	library, stand := start(t)
	stand.Find(func(standin.Search) standin.Hits {
		hits := []standin.Passage{standin.Original("Take the train.")}
		return standin.Hits{Completeness: "partial", Missing: []string{"imap"}, Passages: hits}
	})
	found, err := library.Search(servicetest.Run(t), wish)
	if err != nil || found.Complete || !slices.Equal(found.Missing, []string{"imap"}) || len(found.Passages) != 1 {
		t.Errorf("found %+v, %v", found, err)
	}
	stand.Find(func(standin.Search) standin.Hits { return standin.Hits{Completeness: "unavailable"} })
	_, err = library.Search(servicetest.Run(t), wish)
	if failure, is := errors.AsType[*answers.Failure](err); !is || failure.Part != answers.Knowledge {
		t.Errorf("no source at all gives %v", err)
	}
}

func TestAPassageIsReadAgain(t *testing.T) {
	library, stand := start(t)
	document := standin.Original("Take the train.")
	stand.Release(document)
	found, err := library.Passage(servicetest.Run(t), document.ID)
	if err != nil || found == nil || found.Text != "Take the train." {
		t.Fatalf("found %+v, %v", found, err)
	}
	stand.Withdraw(document.ID)
	if found, err = library.Passage(servicetest.Run(t), document.ID); found != nil || err != nil {
		t.Errorf("a passage that is gone gives %+v, %v", found, err)
	}
}

// Nobody takes a reference for one in force because K09 says nothing about it, or something strange.
func TestOnlyAWholeAnswerAboutReferencesCounts(t *testing.T) {
	kernel := trusttest.New(t)
	stand := standin.StartKnowledge(t, kernel)
	log := knowledge.NewLog(kernel.Client("k05", knowledge.Provider(stand.Address), nil))
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(knowledge.DeletionPurpose))
	defer cancel()
	cited := []wire.ID{wire.NewID(), wire.NewID(), wire.NewID(), wire.NewID()}
	stand.Stand("ended", cited[1])
	stand.Stand("deleted", cited[2])
	stand.Stand("unknown", cited[3])
	want := deletions.Standing{Unknown: cited[3:], Lost: []deletions.Loss{
		{Source: cited[1], Reason: deletions.StatementEnded}, {Source: cited[2], Reason: deletions.SourceDeleted},
	}}
	if standing, err := log.Standing(ctx, cited); err != nil || !reflect.DeepEqual(standing, want) {
		t.Errorf("K09 says %+v, %v", standing, err)
	}
	for name, change := range map[string]func([]standin.Reference) []standin.Reference{
		"nothing":     func([]standin.Reference) []standin.Reference { return nil },
		"one missing": func(all []standin.Reference) []standin.Reference { return all[1:] },
		"one twice":   func(all []standin.Reference) []standin.Reference { return append(all, all[0]) },
		"another one": func(all []standin.Reference) []standin.Reference {
			return append(all, standin.Reference{ID: wire.NewID(), State: "in_force"})
		},
	} {
		stand.Distort(change)
		standing, err := log.Standing(ctx, cited)
		if err == nil || !reflect.DeepEqual(standing, deletions.Standing{}) {
			t.Errorf("%s: K09 says %+v, %v", name, standing, err)
		}
	}
}

// Every error of K09 has a reaction: the person is refused, or the knowledge is missing.
func TestEveryErrorOfK09HasAReaction(t *testing.T) {
	library, stand := start(t)
	for _, entry := range stand.Errors.Entries() {
		stand.Fail(entry.Code)
		_, err := library.Search(servicetest.Run(t), wish)
		want := "without knowledge"
		switch class, _, _ := strings.Cut(entry.Code, "."); class {
		case "forbidden":
			want = "k05.forbidden.denied"
		case "invalid", "conflict":
			want = "k05.internal.unexpected"
		}
		found := "nothing"
		if failure, is := errors.AsType[*answers.Failure](err); is {
			found = "without " + string(failure.Part)
		} else if own, known := problem.As(err); known {
			found = own.Code
		}
		if found != want {
			t.Errorf("%s: %s, not %s (%v)", entry.Code, found, want, err)
		}
	}
}
