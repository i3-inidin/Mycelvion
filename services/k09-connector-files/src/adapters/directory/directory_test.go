package directory

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
)

// share is a directory on the disk of the test.
type share struct {
	*Directory

	t *testing.T
}

func newShare(t *testing.T) *share {
	t.Helper()
	return &share{New(t.TempDir()), t}
}

// put writes a file.
func (s *share) put(name, content string) {
	s.t.Helper()
	place := filepath.Join(s.path, name)
	s.must(os.MkdirAll(filepath.Dir(place), 0o700))
	s.must(os.WriteFile(place, []byte(content), 0o600))
}

func (s *share) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// link makes a link in the directory.
func (s *share) link(to, name string) {
	s.t.Helper()
	s.must(os.Symlink(to, filepath.Join(s.path, name)))
}

// shows returns the items that a sync sees, by their IDs.
func (s *share) shows() map[string]connector.Item {
	s.t.Helper()
	found := map[string]connector.Item{}
	until, err := s.Changes(s.t.Context(), "", func(change connector.Change) error {
		found[change.ID] = change.Item
		return nil
	})
	s.must(err)
	if until != "" {
		s.t.Errorf("the token %q for a directory, which cannot say what has changed", until)
	}
	return found
}

// expect checks which items a sync sees.
func (s *share) expect(names ...string) map[string]connector.Item {
	s.t.Helper()
	found := s.shows()
	for _, name := range names {
		if _, known := found[name]; !known {
			s.t.Errorf("%s is missing", name)
		}
	}
	if len(found) != len(names) {
		s.t.Errorf("%d items, expected %q: %v", len(found), names, found)
	}
	return found
}

// read returns the content of an item.
func (s *share) read(item connector.Item) (string, error) {
	content, err := s.Content(s.t.Context(), item)
	if err != nil {
		return "", err
	}
	text, err := io.ReadAll(content)
	return string(text), errors.Join(err, content.Close())
}

func TestFilesAreItems(t *testing.T) {
	share := newShare(t)
	share.put("Handbook/2026/Travel rules.DOCX", "By train.")
	share.put("Handbook/notes", "?")
	share.put("welcome.txt", "Hello.")
	share.put("Handbook/.draft.txt", "hidden")
	share.put(".snapshot/welcome.txt", "hidden")
	share.put("Handbook/~$Travel rules.DOCX", "a lock of Office")
	found := share.expect("Handbook/2026/Travel rules.DOCX", "Handbook/notes", "welcome.txt")
	rules := found["Handbook/2026/Travel rules.DOCX"]
	if rules.Container != "Handbook" || rules.Title != "Travel rules.DOCX" || rules.Size != 9 ||
		!strings.HasSuffix(rules.MediaType, "wordprocessingml.document") || time.Since(rules.Modified) > time.Hour {
		t.Errorf("item %+v", rules)
	}
	if notes := found["Handbook/notes"]; notes.MediaType != unknown {
		t.Errorf("a file whose name says nothing has the format %s", notes.MediaType)
	}
	if welcome := found["welcome.txt"]; welcome.Container != "" {
		t.Errorf("a file at the top is in %s", welcome.Container)
	}
	if content, err := share.read(rules); err != nil || content != "By train." {
		t.Errorf("content %q, %v", content, err)
	}
}

func TestLinksLeadNowhere(t *testing.T) {
	share := newShare(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	share.must(os.WriteFile(outside, []byte("secret"), 0o600))
	share.put("board/salaries.txt", "secret")
	share.put("all/rules.txt", "By train.")
	share.link(outside, "all/outside.txt")
	share.link("../board/salaries.txt", "all/salaries.txt")
	share.link("board", "everybody")
	found := share.expect("board/salaries.txt", "all/rules.txt")

	// Somebody puts a link into the place of a file or a directory after the sync has seen it.
	rules, salaries := found["all/rules.txt"], found["board/salaries.txt"]
	rules.Version = salaries.Version
	share.must(os.Remove(filepath.Join(share.path, "all/rules.txt")))
	share.link("../board/salaries.txt", "all/rules.txt")
	if content, err := share.read(rules); !errors.Is(err, connector.ErrGone) {
		t.Errorf("the link to a file gives %q, %v", content, err)
	}
	salaries.ID = "everybody/salaries.txt"
	if content, err := share.read(salaries); !errors.Is(err, connector.ErrGone) {
		t.Errorf("the link to a directory gives %q, %v", content, err)
	}
}

func TestAShareThatIsNotThereIsNoEmptySource(t *testing.T) {
	share := newShare(t)
	for name, change := range map[string]func(){
		"nothing in it":  func() {},
		"no file in it":  func() { share.must(os.MkdirAll(filepath.Join(share.path, "all", "old"), 0o700)) },
		"not even there": func() { share.must(os.RemoveAll(share.path)) },
	} {
		change()
		_, err := share.Changes(t.Context(), "", func(connector.Change) error { return nil })
		if !errors.Is(err, connector.ErrAway) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, isThere := range []bool{true, false} {
		share.must(os.RemoveAll(share.path))
		if isThere {
			share.must(os.Mkdir(share.path, 0o700))
		}
		if _, err := share.read(connector.Item{ID: "all/rules.txt"}); !errors.Is(err, connector.ErrAway) {
			t.Errorf("a file of a share that is gone: %v", err)
		}
	}
}

func TestEveryChangeOfAFileIsAVersion(t *testing.T) {
	share := newShare(t)
	share.put("all/rules.txt", "By train.")
	place, seen := filepath.Join(share.path, "all/rules.txt"), share.shows()["all/rules.txt"]
	if again := share.shows()["all/rules.txt"]; again != seen {
		t.Errorf("an unchanged file is %+v and then %+v", seen, again)
	}
	for name, change := range map[string]func(){
		"content": func() { share.put("all/rules.txt", "By bus.") },
		"other content with the same size and time": func() {
			share.put("all/rules.txt", "By boat!!")
			share.must(os.Chtimes(place, seen.Modified, seen.Modified))
		},
		"rights": func() { share.must(os.Chmod(place, 0o400)) },
	} {
		before := share.shows()["all/rules.txt"]
		time.Sleep(20 * time.Millisecond)
		change()
		if now := share.shows()["all/rules.txt"]; now.Version == before.Version {
			t.Errorf("%s: the version is still %s", name, now.Version)
		}
		if _, err := share.read(before); !errors.Is(err, errChanged) {
			t.Errorf("%s: the old version can still be read: %v", name, err)
		}
		share.must(os.Chmod(place, 0o600))
	}
}

func TestAFileThatChangesWhileItIsRead(t *testing.T) {
	share := newShare(t)
	share.put("all/rules.txt", "By train.")
	content, err := share.Content(t.Context(), share.shows()["all/rules.txt"])
	share.must(err)
	time.Sleep(20 * time.Millisecond)
	share.put("all/rules.txt", "By")
	if err := content.Close(); !errors.Is(err, errChanged) {
		t.Errorf("half a file counts as a whole one: %v", err)
	}
}

func TestWhatTheUnitMayNotReadIsGone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("this user may read everything")
	}
	share := newShare(t)
	share.put("all/rules.txt", "By train.")
	share.put("board/salaries.txt", "secret")
	closed := filepath.Join(share.path, "board")
	share.must(os.Chmod(closed, 0o000))
	t.Cleanup(func() { share.must(os.Chmod(closed, 0o700)) }) //nolint:gosec // without it nobody can remove it
	rules := share.expect("all/rules.txt")["all/rules.txt"]
	share.must(os.Chmod(filepath.Join(share.path, rules.ID), 0o000))
	if _, err := share.read(share.shows()[rules.ID]); !errors.Is(err, connector.ErrGone) {
		t.Errorf("a file without the right to read it: %v", err)
	}
	rules.ID = "all/other.txt"
	if _, err := share.read(rules); !errors.Is(err, connector.ErrGone) {
		t.Errorf("a file that is not there: %v", err)
	}
}

func TestAPathThatIsTooLongIsNamedOnce(t *testing.T) {
	share := newShare(t)
	deep := "all" + strings.Repeat("/"+strings.Repeat("d", 100), 6)
	share.put(deep+"/a.txt", "a")
	share.put(deep+"/b.txt", "b")
	found := slices.Collect(maps.Keys(share.shows()))
	if len(found) != 1 || len(found[0]) <= longest {
		t.Errorf("items %q", found)
	}
}

func TestASyncThatEndsStopsTheWalk(t *testing.T) {
	share := newShare(t)
	share.put("all/a.txt", "a")
	share.put("all/b.txt", "b")
	enough := errors.New("enough")
	visits := 0
	_, err := share.Changes(t.Context(), "", func(connector.Change) error { visits++; return enough })
	if !errors.Is(err, enough) || visits != 1 {
		t.Errorf("%d visits after an error: %v", visits, err)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	_, err = share.Changes(ended, "", func(connector.Change) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the walk goes on: %v", err)
	}
}
