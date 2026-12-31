// The search of a component for the entries it has written itself.

package trusttest

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// searchPage is the number of entries in one answer. It is small, so that tests see several pages.
const searchPage = 3

// searchEntries finds entries of the calling component in a run, or those of one type since a time.
func (c *Chain) searchEntries(_ context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	isBounded := query.Get("run") != "" || query.Get("type") != "" && query.Get("from") != ""
	if request.Call.Token != nil || !isBounded {
		return nil, c.catalogue.New("forbidden.denied")
	}
	after := -1
	if text := query.Get("after"); text != "" {
		var err error
		if after, err = strconv.Atoi(text); err != nil {
			return nil, c.catalogue.New("invalid.request")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure != "" {
		return nil, c.catalogue.New(c.failure)
	}
	number, in := c.epoch(request)
	if in == nil {
		return nil, c.catalogue.New("invalid.not_found")
	}
	answer, found := map[string]any{}, []map[string]any{}
	for place := after + 1; place < len(in.entries); place++ {
		if !in.isWanted(place, request) {
			continue
		}
		if len(found) == searchPage {
			answer["next_after"] = found[searchPage-1]["sequence"]
			break
		}
		found = append(found, in.stored(number, place))
	}
	answer["entries"], answer["epoch"] = found, number
	return server.JSON(http.StatusOK, answer), nil
}

// isWanted reports whether a component has written the entry at a place and looks for it.
func (t *tree) isWanted(place int, request *server.Request) bool {
	entry, query := t.entries[place], request.Query
	if component(entry.Source) != component(request.Call.Caller) {
		return false
	}
	if from, err := wire.ParseTimestamp(query.Get("from")); err == nil && t.times[place].Before(from.Time) {
		return false
	}
	return (query.Get("run") == "" || query.Get("run") == string(entry.Run)) &&
		(query.Get("type") == "" || query.Get("type") == entry.Type)
}

// component returns the number in the name of a workload, e.g. k09 for k09-ingest.
func component(workload string) string {
	number, _, _ := strings.Cut(workload, "-")
	return number
}
