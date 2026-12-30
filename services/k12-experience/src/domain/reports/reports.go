// Package reports counts runs without showing people (K12 LLD 4.1; I-12, D4). Nobody can see in a report
// what a single person asked or how often.
package reports

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// What a report counts by.
const (
	Outcome  = "outcome"
	Source   = "source"
	Feedback = "feedback"
)

// Months is how long a report can reach, and how long run records are kept.
const Months = 13

// ErrPeriod is returned for days that no report can be about.
var ErrPeriod = errors.New("a report is about at least one day and at most 13 months")

// Period is the time from the beginning of the first day to the end of the last one, in UTC.
type Period struct {
	From, Until time.Time
}

// Days returns the period of a report by its first and its last day.
func Days(first, last string) (Period, error) {
	from, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return Period{}, errors.Join(ErrPeriod, err)
	}
	until, err := time.Parse(time.DateOnly, last)
	if err != nil {
		return Period{}, errors.Join(ErrPeriod, err)
	}
	until = until.AddDate(0, 0, 1)
	if !from.Before(until) || until.After(from.AddDate(0, Months, 0)) {
		return Period{}, ErrPeriod
	}
	return Period{from, until}, nil
}

// Row counts the runs of a task type with the same value, e.g. those that ended in the same way.
type Row struct {
	Task  string `json:"task"`
	Value string `json:"value"`
	Runs  int64  `json:"runs"`
	// Personal says that people are behind some of the runs, and not only services.
	Personal bool `json:"-"`
	// People are those of them that are known, each as "<year>/<hash>", or at least Enough of them.
	// Whoever had their records erased is not known any more.
	People []string `json:"-"`
}

// Least is how many people have to be behind a figure before others may see it.
type Least int

// Enough is how many entries in the people of a row always decide the rule: a report touches at most
// three calendar years, and a person has another hash in each.
func (l Least) Enough() int { return 3 * int(l) }

// shows reports whether enough people are behind a figure. Over a change of year a person has two
// hashes, so what counts is the largest number within one year: never more people than there were.
func (l Least) shows(people []string) bool {
	known, years := map[string]bool{}, map[string]int{}
	for _, each := range people {
		if known[each] {
			continue
		}
		known[each] = true
		year, _, _ := strings.Cut(each, "/")
		if years[year]++; years[year] >= int(l) {
			return true
		}
	}
	return false
}

// Report is the answer to whoever sets up the knowledge of an area.
type Report struct {
	By       string `json:"by"`
	From     string `json:"from"`
	To       string `json:"to"`
	Rows     []Row  `json:"rows"`
	Other    int64  `json:"other,omitzero"`
	Withheld bool   `json:"withheld"`
}

// Fill puts the rows into the report. Those with too few people behind them go into other, and as long
// as other has too few, the smallest of the remaining rows joins it. If that is not enough, the report
// says that something is withheld. The runs of services concern nobody.
func (r *Report) Fill(rows []Row, least Least) {
	r.Rows = []Row{}
	var others []string
	var few int64
	enough := []Row{}
	for _, row := range rows {
		switch {
		case !row.Personal:
			r.Rows = append(r.Rows, row)
		case least.shows(row.People):
			enough = append(enough, row)
		default:
			others, few = append(others, row.People...), few+row.Runs
		}
	}
	slices.SortStableFunc(enough, func(a, b Row) int { return int(a.Runs - b.Runs) })
	for few > 0 && !least.shows(others) && len(enough) > 0 {
		others, few = append(others, enough[0].People...), few+enough[0].Runs
		enough = enough[1:]
	}
	if r.Withheld = few > 0 && !least.shows(others); !r.Withheld {
		r.Other = few
	}
	r.Rows = append(r.Rows, enough...)
	slices.SortFunc(r.Rows, func(a, b Row) int {
		return strings.Compare(a.Task+"\n"+a.Value, b.Task+"\n"+b.Value)
	})
}
