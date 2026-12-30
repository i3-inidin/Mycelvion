// The dashboards of K15 as somebody sees them who opens them through K01: every panel gets an answer to
// its questions (K15 LLD 1.1).

package checks

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// dashboards is the program that shows what the stores of K15 hold, viewer the component that may
	// open it.
	dashboards = "k15-dashboards"
	viewer     = "k01"
	// runDashboard shows everything about one run.
	runDashboard = "run"
)

// dashboard is what a dashboard asks.
type dashboard struct {
	Time struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"time"`
	Panels []panel `json:"panels"`
}

// panel is one part of a dashboard with its questions to a store.
type panel struct {
	Title     string           `json:"title"`
	Store     any              `json:"datasource"`
	Questions []map[string]any `json:"targets"`
}

// shown opens all dashboards that the unit has files of, and asks the questions of their panels for one
// unit and for the run of the broken one. It returns the panels that have nothing to show. That is a fault
// only where a dashboard shows this run, because the stores have everything of it.
func shown(ctx context.Context, stand *containers.Stand, units *installation.Installation) ([]string, error) {
	if _, err := ask(ctx, stand, viewer, dashboards, "/api/dashboards/home"); err != nil {
		return nil, err
	}
	// What a person would choose in the dashboards.
	chosen := strings.NewReplacer("$unit", units.Users(collector)[0], "$run", brokenRun, "$trace", brokenTrace)
	var empty []string
	var faults []error
	for _, name := range dashboardsOf(units) {
		opened, err := open(ctx, stand, name, chosen)
		if err != nil {
			faults = append(faults, err)
			continue
		}
		for _, each := range opened.Panels {
			place := name + ": " + each.Title
			something, err := answered(ctx, stand, opened, each)
			switch {
			case err != nil:
				faults = append(faults, fmt.Errorf("%s: %w", place, err))
			case !something && name == runDashboard:
				faults = append(faults, fmt.Errorf("%s: shows nothing of the broken report", place))
			case !something:
				empty = append(empty, place)
			}
		}
	}
	return empty, errors.Join(faults...)
}

// dashboardsOf returns the names of the dashboards that a file describes.
func dashboardsOf(units *installation.Installation) []string {
	var names []string
	for _, unit := range units.Units {
		if unit.Workload != dashboards {
			continue
		}
		for file := range unit.Program.Content {
			if name, isJSON := strings.CutSuffix(path.Base(file), ".json"); isJSON {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

// open returns a dashboard as the program knows it, with what a person has chosen in it.
func open(ctx context.Context, stand *containers.Stand, name string, chosen *strings.Replacer) (dashboard, error) {
	var answer struct {
		Dashboard dashboard `json:"dashboard"`
	}
	text, err := ask(ctx, stand, viewer, dashboards, "/api/dashboards/uid/"+name)
	if err != nil {
		return answer.Dashboard, err
	}
	if err := json.Unmarshal([]byte(chosen.Replace(text)), &answer); err != nil {
		return answer.Dashboard, fmt.Errorf("read the dashboard %s: %w", name, err)
	}
	return answer.Dashboard, nil
}

// answered asks the questions of a panel as a browser does, and reports whether there is something to
// show. The program answers with an error when a store does not understand one of them.
func answered(ctx context.Context, stand *containers.Stand, of dashboard, each panel) (bool, error) {
	for _, question := range each.Questions {
		question["datasource"], question["intervalMs"], question["maxDataPoints"] = each.Store, 15000, 240
	}
	body, err := json.Marshal(map[string]any{"from": of.Time.From, "to": of.Time.To, "queries": each.Questions})
	if err != nil {
		return false, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, stand.Address(dashboards)+"/api/ds/query",
		bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	request.Header.Set("Content-Type", "application/json")
	content, err := exchange(stand, viewer, dashboards, request)
	if err != nil {
		return false, err
	}
	return hasValue(content)
}

// hasValue reports whether an answer of the stores has at least one value.
func hasValue(content []byte) (bool, error) {
	var answer struct {
		Results map[string]struct {
			Frames []struct {
				Data struct {
					Values [][]any `json:"values"`
				} `json:"data"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := json.Unmarshal(content, &answer); err != nil {
		return false, fmt.Errorf("read the answer to a panel: %w", err)
	}
	for _, result := range answer.Results {
		for _, frame := range result.Frames {
			if slices.ContainsFunc(frame.Data.Values, func(column []any) bool { return len(column) > 0 }) {
				return true, nil
			}
		}
	}
	return false, nil
}
