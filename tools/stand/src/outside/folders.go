// The shared folders of the ERP system, in which it keeps documents.

package outside

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

const (
	// folders is the path of the files of one folder.
	folders = "/api/v2/folders/{folder}/files"
	// sharedFolder is the only folder there is.
	sharedFolder = "team-notes"
)

// draft is what somebody wants to have written. Location is the folder once more, because whoever asks
// for permission names it there.
type draft struct {
	Location  string  `json:"location"`
	Name      string  `json:"name"`
	Content   *string `json:"content"`
	MediaType string  `json:"media_type,omitzero"`
	Overwrite bool    `json:"overwrite,omitzero"`
}

// stored is a document in the folder. Requests has the references of the requests that have written it.
type stored struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Content   string   `json:"content"`
	MediaType string   `json:"media_type,omitzero"`
	Requests  []string `json:"requests"`
}

// folder keeps the files.
type folder struct {
	mu      sync.Mutex
	files   []stored
	written int
}

// serve adds the paths of the folder.
func (f *folder) serve(paths *http.ServeMux) {
	paths.HandleFunc("GET "+folders, inFolder(f.list))
	paths.HandleFunc("POST "+folders, inFolder(f.write))
	paths.HandleFunc("DELETE "+folders+"/{file}", inFolder(f.remove))
}

// inFolder refuses requests about folders that do not exist.
func inFolder(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("folder") != sharedFolder {
			refuse(w, http.StatusNotFound, "there is no such folder")
			return
		}
		next(w, r)
	}
}

// list answers with all files and what is in them.
func (f *folder) list(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer(w, http.StatusOK, map[string][]stored{"files": f.files})
}

// write makes a file, or a new content for one if the request says so.
func (f *folder) write(w http.ResponseWriter, r *http.Request) {
	var wanted draft
	if err := take(w, r, &wanted); err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	if wanted.Location != sharedFolder {
		refuse(w, http.StatusUnprocessableEntity, "the location is another folder")
		return
	}
	if wanted.Name == "" || strings.ContainsAny(wanted.Name, `/\`) || wanted.Content == nil {
		refuse(w, http.StatusUnprocessableEntity, "the file is not complete")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	index := slices.IndexFunc(f.files, func(each stored) bool { return each.Name == wanted.Name })
	status := http.StatusOK
	switch {
	case index < 0:
		f.written++
		f.files = append(f.files, stored{ID: fmt.Sprintf("F-%d", f.written), Name: wanted.Name})
		index, status = len(f.files)-1, http.StatusCreated
	case !wanted.Overwrite:
		refuse(w, http.StatusConflict, "there is a file with this name")
		return
	}
	kept := &f.files[index]
	kept.Content, kept.MediaType = *wanted.Content, wanted.MediaType
	kept.Requests = append(kept.Requests, r.Header.Get(referenceHeader))
	answer(w, status, map[string]string{"id": kept.ID, "name": kept.Name})
}

// remove deletes a file.
func (f *folder) remove(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	index := slices.IndexFunc(f.files, func(each stored) bool { return each.ID == r.PathValue("file") })
	if index < 0 {
		refuse(w, http.StatusNotFound, "there is no such file")
		return
	}
	f.files = slices.Delete(f.files, index, index+1)
	w.WriteHeader(http.StatusNoContent)
}
