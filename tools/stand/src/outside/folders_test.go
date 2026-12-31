package outside

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"
)

const (
	allFiles = "/api/v2/folders/team-notes/files"
	note01   = `{"location": "team-notes", "name": "note.txt", "content": "The meeting is at ten."}`
	note02   = `{"location": "team-notes", "name": "note.txt", "content": "", "overwrite": true}`
)

// written returns the files of the shared folder.
func written(t *testing.T, system http.Handler) []stored {
	t.Helper()
	recorder := asked(t, system, "right", "GET "+allFiles, "")
	var found struct {
		Files []stored `json:"files"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &found); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("status %d, %v", recorder.Code, err)
	}
	return found.Files
}

func TestTheFolderKeepsWhatIsWritten(t *testing.T) {
	system := newERP("right")
	for _, step := range []struct {
		line, body string
		status     int
		content    []string
	}{
		{"POST " + allFiles, note01, http.StatusCreated, []string{"The meeting is at ten."}},
		{"POST " + allFiles, note01, http.StatusConflict, []string{"The meeting is at ten."}},
		{"POST " + allFiles, note02, http.StatusOK, []string{""}},
		{"DELETE " + allFiles + "/F-1", "", http.StatusNoContent, nil},
		{"DELETE " + allFiles + "/F-1", "", http.StatusNotFound, nil},
		{"POST " + allFiles, note02, http.StatusCreated, []string{""}},
	} {
		if got := asked(t, system, "right", step.line, step.body); got.Code != step.status {
			t.Errorf("%s: status %d, %s", step.line, got.Code, got.Body)
		}
		var content []string
		for _, each := range written(t, system) {
			content = append(content, each.Content)
		}
		if !slices.Equal(content, step.content) {
			t.Errorf("after %s the files have %q", step.line, content)
		}
	}
	if last := written(t, system)[0]; last.ID != "F-2" || !slices.Equal(last.Requests, []string{"request of POST"}) {
		t.Errorf("the new file is %+v", last)
	}
}

func TestTheFolderRefusesWhatItCannotDo(t *testing.T) {
	system := newERP("right")
	for _, step := range []struct {
		access, line, body string
		status             int
	}{
		{"wrong", "POST " + allFiles, note01, http.StatusUnauthorized},
		{"right", "POST /api/v2/folders/company-01/files", note01, http.StatusNotFound},
		{"right", "POST " + allFiles, `{"location": "other", "name": "a", "content": ""}`, http.StatusUnprocessableEntity},
		{"right", "POST " + allFiles, `{"location": "team-notes", "name": "a"}`, http.StatusUnprocessableEntity},
		{"right", "POST " + allFiles, `{"location": "team-notes", "name": "a/b", "content": ""}`,
			http.StatusUnprocessableEntity},
		{"right", "POST " + allFiles, `{"owner": "somebody"}`, http.StatusBadRequest},
	} {
		if got := asked(t, system, step.access, step.line, step.body); got.Code != step.status {
			t.Errorf("%s %s: status %d, %s", step.line, step.body, got.Code, got.Body)
		}
	}
	if found := written(t, system); len(found) != 0 {
		t.Errorf("the folder has %+v", found)
	}
}
