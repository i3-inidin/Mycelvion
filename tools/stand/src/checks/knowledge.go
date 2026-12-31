// The way of knowledge through the platform (K09 LLD 2.2, 3 and 4): a file becomes a passage that a person
// finds, what they write about it becomes a statement that others find, and it ends when somebody rejects it.

package checks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	knowledgeContract = "k09.retrieval.v1"
	filesConnector    = "k09-connector-files"

	// handbook is the knowledge space here, and also the directory of its source and the name of both.
	handbook = "handbook"
	// subject is a word in everything that anybody finds here.
	subject = "canteen"

	// learning bounds how long it may take until a new source is found: its connector looks once a minute
	// whether it has one. Noticing is the same for a new statement.
	learning = 5 * time.Minute
	noticing = 2 * time.Minute
)

// reader is a person at K01 who works with the knowledge of the area.
type reader struct {
	*person
	calls *client.Client
}

// reader lets a person sign in.
func (c callers) reader(ctx context.Context, name string) (*reader, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := c.signIn(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	calls, err := c.client(ctx, entrance, knowledgeContract, who)
	return &reader{who, calls}, err
}

// call asks K09 for the person, in a run of its own.
func (r *reader) call(ctx context.Context, purpose, operation string, input client.Input, answer any) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	ctx, end = r.behind(ctx)
	defer end()
	if _, err := r.calls.Call(ctx, operation, input, answer); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// evidence is what the check needs of a piece of evidence.
type evidence struct {
	Passage wire.ID `json:"passage"`
	Source  struct {
		Standard string `json:"standard"`
	} `json:"source"`
}

// finds returns what a question about the subject finds: passages of files, or else statements.
func (r *reader) finds(ctx context.Context, statements bool) (ids []wire.ID, err error) {
	var found struct {
		Evidence []evidence `json:"evidence"`
	}
	body := map[string]any{"query": subject, "top_k": 50, "statements_only": statements}
	if err := r.call(ctx, "answer-question", "retrieve", client.Input{Body: body}, &found); err != nil {
		return nil, err
	}
	for _, each := range found.Evidence {
		if (each.Source.Standard == "statement") == statements {
			ids = append(ids, each.Passage)
		}
	}
	return ids, nil
}

// lists returns the statements with a status that the person may read.
func (r *reader) lists(ctx context.Context, status string) (ids []wire.ID, err error) {
	var page []struct {
		ID wire.ID `json:"id"`
	}
	query := url.Values{"status": {status}, "space": {handbook}, "limit": {"100"}}
	err = r.call(ctx, "answer-question", "listStatements", client.Input{Query: query}, &page)
	for _, each := range page {
		ids = append(ids, each.ID)
	}
	return ids, err
}

// writes creates a statement on a passage. Only these groups may read it, or without any all readers of
// its space.
func (r *reader) writes(ctx context.Context, passage wire.ID, groups ...string) (wire.ID, error) {
	body := map[string]any{
		"space": handbook, "text": "The " + subject + " is closed on Sundays, says " + rand.Text() + ".",
		"language": "en", "sources": []wire.ID{passage},
	}
	if len(groups) > 0 {
		body["scope"] = groups
	}
	var made struct {
		ID wire.ID `json:"id"`
	}
	err := r.call(ctx, "learn", "createStatement", single(body), &made)
	return made.ID, err
}

// single is a request that K09 carries out only one time.
func single(body any) client.Input {
	return client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
}

// knowledge checks the whole way.
func (c callers) knowledge(ctx context.Context) error {
	administrator, first := c.reader(ctx, "knowledge-admins-1")
	author, second := c.reader(ctx, "staff-1")
	other, third := c.reader(ctx, "staff-2")
	if err := errors.Join(first, second, third); err != nil {
		return err
	}
	if err := c.furnish(ctx, administrator); err != nil {
		return fmt.Errorf("a source of files: %w", err)
	}
	var passages []wire.ID
	began := time.Now()
	err := until(ctx, learning, func() (err error) {
		if passages, err = author.finds(ctx, false); err == nil && len(passages) == 0 {
			err = errors.New("nobody finds the file")
		}
		return err
	})
	if err != nil {
		return err
	}
	fmt.Printf("a file is found %s after its source was set up\n", time.Since(began).Round(time.Second))
	return stated(ctx, author, other, passages[0])
}

// furnish sets up the knowledge space with a source that has one file, unless an earlier check has.
func (c callers) furnish(ctx context.Context, administrator *reader) error {
	text := []byte("The " + subject + " opens at seven.\n")
	if err := c.stand.Give(filesConnector, "FILES_DIR", handbook+"/"+subject+".txt", text); err != nil {
		return err
	}
	const purpose = "operations"
	var sources []struct {
		Name string `json:"name"`
	}
	if err := administrator.call(ctx, purpose, "listSources", client.Input{}, &sources); err != nil {
		return err
	}
	for _, each := range sources {
		if each.Name == handbook {
			return nil
		}
	}
	everybody := []string{"staff"}
	space := client.Input{Path: map[string]string{"space": handbook}, Body: map[string]any{
		"name": handbook, "data_class": "internal", "writers": everybody, "readers": everybody,
	}}
	if err := administrator.call(ctx, purpose, "configureSpace", space, nil); err != nil {
		return err
	}
	return administrator.call(ctx, purpose, "configureSource", single(map[string]any{
		"name": handbook, "standard": "files", "connector": filesConnector, "area": "default", "space": handbook,
		"rights_mode": "mapped", "mapping": map[string][]string{handbook: everybody}, "writers": "curated",
		"live": false, "data_class_default": "internal",
	}), nil)
}

// stated checks what becomes of two statements on a passage: one for everybody, and one that the other person
// must not read.
func stated(ctx context.Context, author, other *reader, passage wire.ID) error {
	open, firstErr := author.writes(ctx, passage)
	hidden, secondErr := author.writes(ctx, passage, "knowledge-admins")
	if err := errors.Join(firstErr, secondErr); err != nil {
		return err
	}
	began := time.Now()
	err := until(ctx, noticing, func() error {
		found, err := author.finds(ctx, true)
		return errors.Join(err, compare("the author finds", found, []wire.ID{open, hidden}, nil))
	})
	if err != nil {
		return err
	}
	fmt.Printf("statements are found %s after they were written\n", time.Since(began).Round(time.Second))
	found, foundErr := other.finds(ctx, true)
	listed, listedErr := other.lists(ctx, "proposal")
	err = errors.Join(foundErr, listedErr,
		compare("somebody else finds", found, []wire.ID{open}, []wire.ID{hidden}),
		compare("somebody else lists", listed, []wire.ID{open}, []wire.ID{hidden}))
	if err != nil {
		return err
	}
	// From this answer on nobody finds it any more, whatever the index still has.
	reject := client.Input{
		Path: map[string]string{"statement": string(open)},
		Body: map[string]any{"status": "rejected", "justification": "It is open."},
	}
	if err := other.call(ctx, "learn", "reviewStatement", reject, nil); err != nil {
		return err
	}
	found, foundErr = author.finds(ctx, true)
	listed, listedErr = author.lists(ctx, "rejected")
	return errors.Join(foundErr, listedErr,
		compare("after the end the author finds", found, []wire.ID{hidden}, []wire.ID{open}),
		compare("after the end the author lists", listed, []wire.ID{open}, []wire.ID{hidden}))
}

// compare checks that everything wanted is among what was found, and nothing of what must not be.
func compare(what string, found, wanted, unwanted []wire.ID) error {
	var faults []error
	for _, id := range wanted {
		if !slices.Contains(found, id) {
			faults = append(faults, fmt.Errorf("%s not %s", what, id))
		}
	}
	for _, id := range unwanted {
		if slices.Contains(found, id) {
			faults = append(faults, fmt.Errorf("%s %s", what, id))
		}
	}
	return errors.Join(faults...)
}
