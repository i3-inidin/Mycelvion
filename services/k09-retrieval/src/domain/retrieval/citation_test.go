// Tests of passages and originals that somebody asks for by their names.

package retrieval_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

func TestACitedPassageStaysAsItWas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		cited := stage.add(t, stage.addSource("graph"), "Trips are free.")
		found, err := stage.service().Passage(t.Context(), everybody, cited.known.Passage.ID)
		if err != nil || found.Text != "Trips are free." || found.Title != "About Trips are free." ||
			stage.opened != 0 {
			t.Fatalf("%+v, %v", found, err)
		}
		// Later the item has another content and another name.
		cited.known.Current, cited.object.Revision, cited.object.Described = false, 2, wire.SHA256(nil)
		found, err = stage.service().Passage(t.Context(), everybody, cited.known.Passage.ID)
		if err != nil || found.Text != "Trips are free." || found.Title != "As it was" ||
			found.Source.Link != "https://files.example.org/old" || found.Anchor.Revision != 1 {
			t.Errorf("%+v, %v", found, err)
		}
		if len(stage.proven) != 2 || found.Evidence.Sequence != 2 {
			t.Errorf("proven are %+v", stage.proven)
		}
	})
}

func TestWhatMustNotBeSeenDoesNotExist(t *testing.T) {
	for name, change := range map[string]func(stage *standIns, cited *paper){
		"unknown":             func(_ *standIns, cited *paper) { cited.known, cited.object = nil, nil },
		"denied":              func(stage *standIns, cited *paper) { stage.denied = append(stage.denied, cited) },
		"deleted":             func(_ *standIns, cited *paper) { cited.object = nil },
		"of a stopped source": func(stage *standIns, _ *paper) { stage.sources[0].Stopped = true },
		"in another space":    func(stage *standIns, _ *paper) { stage.sources[0].Space = "team" },
		"with changed rights": func(_ *standIns, cited *paper) { cited.object.Rights = 2 },
		"restricted":          func(stage *standIns, _ *paper) { stage.sources[0].DataClassDefault = "restricted" },
		"deleted during the decision": func(stage *standIns, cited *paper) {
			stage.meanwhile = func() { cited.object = nil }
			stage.faults = map[string]error{"get": errors.New("gone"), "content": errors.New("gone")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stage := newArea()
				source := stage.addSource("graph")
				source.Space = "handbook"
				cited := stage.add(t, source, "Trips are free.")
				passage, object := cited.known.Passage.ID, cited.object.ID
				before := *cited.object
				change(stage, cited)
				reader := retrieval.Reader{Area: area, Spaces: []string{"handbook"}}
				stage.takes["decide"] = 70 * time.Millisecond
				began := time.Now()
				found, err := stage.service().Passage(t.Context(), reader, passage)
				if found != nil || !unseen(err) || time.Since(began) != 500*time.Millisecond {
					t.Errorf("the passage: %+v, %v after %s", found, err, time.Since(began))
				}
				if cited.known != nil && cited.object == nil && name != "deleted" {
					cited.object = &before
				}
				began = time.Now()
				original, err := stage.service().Original(t.Context(), reader, object, 1)
				if original != nil || !unseen(err) || time.Since(began) != 500*time.Millisecond {
					t.Errorf("the original: %+v, %v after %s", original, err, time.Since(began))
				}
				if len(stage.proven) != 0 {
					t.Errorf("proven are %+v", stage.proven)
				}
			})
		})
	}
}

// unseen reports whether an error says that something does not exist.
func unseen(err error) bool {
	return err != nil && problems.From(err).Code == "k09.invalid.not_found"
}

func TestAReasonThatIsNoSecret(t *testing.T) {
	for name, each := range map[string]struct {
		change func(stage *standIns, cited *paper)
		code   string
	}{
		"the source must confirm": {func(stage *standIns, _ *paper) {
			stage.sources[0].DataClassDefault, stage.sources[0].Live = "restricted", true
		}, "k09.unavailable.not_built"},
		"the index lost the text": {func(_ *standIns, cited *paper) { cited.entry = nil }, "k09.internal.bad_response"},
		"the index has another text": {func(_ *standIns, cited *paper) {
			cited.entry.Passage.Text = "Trips cost money."
		}, "k09.internal.bad_response"},
		"no index": {func(stage *standIns, _ *paper) {
			stage.faults["get"] = problems.New("unavailable.provider")
		}, "k09.unavailable.provider"},
		"no keys": {func(stage *standIns, cited *paper) {
			cited.object.Described = wire.SHA256(nil)
			stage.faults["open"] = problems.New("halted.keys")
		}, "k09.halted.keys"},
		"no evidence": {func(stage *standIns, _ *paper) {
			stage.faults["prove"] = problems.New("halted.evidence")
		}, "k09.halted.evidence"},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage := newArea()
			cited := stage.add(t, stage.addSource("graph"), "Trips are free.")
			each.change(stage, cited)
			found, err := stage.service().Passage(t.Context(), everybody, cited.known.Passage.ID)
			if found != nil || err == nil || problems.From(err).Code != each.code {
				t.Errorf("%s: %+v, %v", name, found, err)
			}
		})
	}
}

func TestAnOriginalComesWithItsHash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		cited := stage.add(t, stage.addSource("graph"), "Trips are free.")
		found, err := stage.service().Original(t.Context(), everybody, cited.object.ID, 1)
		if err != nil || string(found.Content) != "the content of text/plain" || found.MediaType != "text/plain" ||
			found.Hash != cited.revision.Content {
			t.Errorf("%+v, %v", found, err)
		}
		if len(stage.proven) != 1 {
			t.Errorf("proven are %+v", stage.proven)
		}
		if _, err := stage.service().Original(t.Context(), everybody, cited.object.ID, 2); !unseen(err) {
			t.Errorf("a revision that does not exist: %v", err)
		}
		for step, reason := range map[string]string{"content": "halted.keys", "prove": "halted.evidence"} {
			stage.faults = map[string]error{step: problems.New(reason)}
			found, err := stage.service().Original(t.Context(), everybody, cited.object.ID, 1)
			if found != nil || err == nil || problems.From(err).Code != "k09."+reason {
				t.Errorf("without %s: %+v, %v", step, found, err)
			}
		}
	})
}
