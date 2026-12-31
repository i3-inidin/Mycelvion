// Tests of the catalogues of K03: what they say about classes and labels, and how a unit gets them.

package catalogue_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const purview = "microsoft-purview"

// follow returns the follower of a component that has not asked yet.
func follow(t *testing.T, kernel *trusttest.Kernel) *catalogue.Follower {
	t.Helper()
	calls := kernel.Client("k09", decision.Provider(kernel.Rules.Address), nil)
	return catalogue.NewFollower(calls, servicetest.Catalogue(t, "k09"), slog.New(slog.DiscardHandler))
}

func TestClassesAndLabelsAsShipped(t *testing.T) {
	follower := follow(t, trusttest.New(t))
	if err := follower.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := follower.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	restricted, _ := current.Class("restricted")
	quarter := wire.Duration(15 * time.Minute)
	if restricted.MaxRightsAge != quarter || restricted.LiveCheck != catalogue.Required {
		t.Errorf("restricted is %+v", restricted)
	}
	special, _ := current.Class("personal-special")
	if special.LiveCheck != catalogue.LiveOnly || special.Rank <= restricted.Rank {
		t.Errorf("special categories are %+v", special)
	}
	if class, known := current.Labelled(purview, "Highly Confidential"); !known || class.ID != "restricted" {
		t.Errorf("the highest label is %+v", class)
	}
	if class, known := current.Labelled(purview, "Top"); known {
		t.Errorf("an unknown label is %+v", class)
	}
	if !current.HasLabels(purview) || current.HasLabels("default_without_label") {
		t.Error("the systems of labels are wrong")
	}
	if class := current.Unlabelled(); class.ID != "confidential" {
		t.Errorf("content without a label is %+v", class)
	}
}

func TestClassesBeginWithTheOneThatNeedsTheLeastProtection(t *testing.T) {
	follower := follow(t, trusttest.New(t))
	if err := follower.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := follower.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	var classes []string
	for _, class := range current.Classes() {
		classes = append(classes, class.ID)
		if class.Description == "" {
			t.Errorf("nobody says what belongs to %s", class.ID)
		}
	}
	if !slices.Equal(classes, []string{"public", "internal", "confidential", "restricted", "personal-special"}) {
		t.Errorf("the classes by rank are %q", classes)
	}
}

func TestPurposesAsShipped(t *testing.T) {
	follower := follow(t, trusttest.New(t))
	if err := follower.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := follower.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if purpose, known := current.Purpose("answer-question"); !known || !purpose.AgentsAllowed ||
		len(purpose.DataClasses) == 0 {
		t.Errorf("answering questions is %+v", purpose)
	}
	if purpose, _ := current.Purpose("personal-memory"); !slices.Equal(purpose.Paths, []string{"f", "l"}) {
		t.Errorf("the own memory is %+v", purpose)
	}
	if purpose, known := current.Purpose("operations"); !known || purpose.AgentsAllowed {
		t.Errorf("operations are %+v", purpose)
	}
	if _, known := current.Purpose("system.catalogues"); known {
		t.Error("a purpose of components is one of people")
	}
}

func TestWithoutCataloguesTheComponentHalts(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Rules.Fail("halted.provider")
	follower := follow(t, kernel)
	if err := follower.Poll(t.Context()); err == nil {
		t.Error("a failed question gives no error")
	}
	_, err := follower.Catalogue()
	if found, isProblem := problem.As(err); !isProblem || found.Code != "k09.halted.provider" {
		t.Errorf("without catalogues: %v", err)
	}
	if follower.Current() == nil {
		t.Error("the unit is ready without catalogues")
	}
}

func TestKnownCataloguesStayInUse(t *testing.T) {
	kernel := trusttest.New(t)
	follower := follow(t, kernel)
	if err := follower.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	first, _ := follower.Catalogue()
	if err := follower.Poll(t.Context()); err != nil {
		t.Errorf("unchanged catalogues: %v", err)
	}
	kernel.Rules.Fail("halted.provider")
	if err := follower.Poll(t.Context()); err == nil {
		t.Error("a failed question gives no error")
	}
	if again, err := follower.Catalogue(); err != nil || again != first {
		t.Errorf("the known catalogues are gone: %v", err)
	}
}

func TestLabelsLeadOnlyToKnownClasses(t *testing.T) {
	const classes = `{"version":"1.0.0","data_classes":[{"id":"public","rank":0,"live_check":"never"}],"label_mapping":`
	for name, labels := range map[string]string{
		"label":   `{"default_without_label":"public","any":{"Open":"open"}}}`,
		"default": `{"default_without_label":"open"}}`,
		"missing": `{}}`,
	} {
		if _, err := catalogue.Read([]byte(classes + labels)); err == nil {
			t.Errorf("%s: an unknown class is accepted", name)
		}
	}
	if _, err := catalogue.Read([]byte(classes + `{"default_without_label":"public"}}`)); err != nil {
		t.Errorf("a mapping without labels: %v", err)
	}
}

func TestRunAsksAtOnceAndEndsWithItsContext(t *testing.T) {
	follower := follow(t, trusttest.New(t))
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- follower.Run(ctx) }()
	for end := time.Now().Add(20 * time.Second); follower.Current() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the catalogues are never read")
		}
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("ordered end gives %v", err)
	}
}
