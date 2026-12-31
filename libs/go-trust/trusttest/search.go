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

// searchEntries finds entries of the calling component by one type and a start time.
func (c *Chain) searchEntries(_ context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	from, err := wire.ParseTimestamp(query.Get("from"))
	if request.Call.Token != nil || query.Get("type") == "" || err != nil {
		return nil, c.catalogue.New("forbidden.denied")
	}
	after := -1
	if text := query.Get("after"); text != "" {
		if after, err = strconv.Atoi(text); err != nil {
			return nil, c.catalogue.New("invalid.request")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure != "" {
		return nil, c.catalogue.New(c.failure)
	}
	answer, found := map[string]any{}, []map[string]any{}
	for place, entry := range c.entries {
		mine := component(entry.Source) == component(request.Call.Caller)
		if place <= after || !mine || entry.Type != query.Get("type") || c.times[place].Before(from.Time) {
			continue
		}
		if len(found) == searchPage {
			answer["next_after"] = found[searchPage-1]["sequence"]
			break
		}
		found = append(found, map[string]any{
			"sequence": place, "leaf": leaf(place), "previous": leaf(place - 1), "type": entry.Type,
			"version": entry.Version, "time": c.times[place], "source": entry.Source, "run": entry.Run,
			"fields": entry.Fields,
		})
	}
	answer["entries"], answer["epoch"] = found, 1
	return server.JSON(http.StatusOK, answer), nil
}

// component returns the number in the name of a workload, e.g. k09 for k09-ingest.
func component(workload string) string {
	number, _, _ := strings.Cut(workload, "-")
	return number
}
