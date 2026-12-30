// Package reports says what others may learn about the usage of an area: sums in which no single person
// can be seen (I-12, K16 LLD 4).
package reports

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

const (
	// Months is for how many months usage is kept.
	Months = 13
	// Other is the key of the row that holds what the others do not show.
	Other = "other"
)

// ErrRange says that there can be no report about a time.
var ErrRange = errors.New("no report about this time")

// Attribute is what the rows of a report stand for.
type Attribute string

// The attributes of k16.budget.v1. Focus is the FOCUS export, which has a row for every month, group
// combination and task type.
const (
	Area  Attribute = "area"
	Group Attribute = "group"
	Task  Attribute = "task"
	Model Attribute = "model"
	Agent Attribute = "agent"
	Day   Attribute = "day"
	Focus Attribute = "focus"
)

// Sum adds up usage.
type Sum struct {
	Cost                 money.Amount
	Calls, Input, Output int64
}

// Part is the usage of an area in one span of a report that is equal in the attributes by which the
// report divides it. The other attributes are empty.
type Part struct {
	// Span is the number of the span, from 0 on.
	Span               int
	Groups             []string
	Task, Model, Agent string
	// People are some of the people behind it: all of them, or as many as a row needs. Those whose
	// data was erased are one person without a name.
	People []string

	Sum
}

// Row is a row of a report.
type Row struct {
	Key string
	// Merged says that the row holds what the others do not show.
	Merged bool

	Sum
}

// Rules are the settings of the installation.
type Rules struct {
	Calendar periods.Calendar
	Least    people.Least
}

// Report asks for the usage of an area on whole days.
type Report struct {
	Rules

	Area wire.Area
	By   Attribute
	Days periods.Period
}

// Since returns the time from which on usage is kept. It is the start of a day, so that no report has
// only a part of one.
func (r Rules) Since(now time.Time) time.Time {
	return r.Calendar.Back(now, Months, 0)
}

// About returns the report about an area for the days from one moment up to another, or ErrRange.
func (r Rules) About(area wire.Area, by Attribute, from, to, now time.Time) (Report, error) {
	if !from.Before(to) {
		return Report{}, fmt.Errorf("%w: it ends before it begins", ErrRange)
	}
	days := r.Calendar.Days(from, to)
	if days.Start.After(now) {
		return Report{}, fmt.Errorf("%w: it is in the future", ErrRange)
	}
	if days.Start.Before(r.Since(now)) {
		return Report{}, fmt.Errorf("%w: usage is kept for %d months", ErrRange, Months)
	}
	// Nothing was used after now, so the days of later months need not be looked at.
	if last := r.Calendar.At(periods.Month, now).End; days.End.After(last) {
		days.End = last
	}
	return Report{Rules: r, Area: area, By: by, Days: days}, nil
}

// Spans returns the spans of time into which the report divides its days. They follow each other
// without a gap.
func (r Report) Spans() []periods.Period {
	switch r.By {
	case Day:
		return r.Calendar.Divide(r.Days, periods.Day)
	case Focus:
		return r.Calendar.Divide(r.Days, periods.Month)
	default:
		return []periods.Period{r.Days}
	}
}

// Divides reports whether usage with different values of an attribute has to be in different parts.
func (r Report) Divides(attribute Attribute) bool {
	return r.By == attribute || r.By == Focus && (attribute == Group || attribute == Task)
}

// Rows returns the rows of a report by one attribute, in the order of their keys; the merged one is the
// last. The sum of the area is shown however few people are behind it: whoever sets its budget has to
// know it.
func (r Report) Rows(parts []Part) []Row {
	least := r.Least
	if r.By == Area {
		least = 0
	}
	sums, rest := merge(parts, r.keys(), least)
	rows := make([]Row, 0, len(sums)+1)
	for _, key := range slices.Sorted(maps.Keys(sums)) {
		rows = append(rows, Row{Key: key, Sum: sums[key]})
	}
	if rest != nil {
		rows = append(rows, Row{Key: Other, Merged: true, Sum: *rest})
	}
	return rows
}

// keys returns what finds the rows in which a part counts. A part without a value has none.
func (r Report) keys() func(part Part) []string {
	spans := r.Spans()
	return func(part Part) []string {
		key := ""
		switch r.By {
		case Group:
			return part.Groups
		case Task:
			key = part.Task
		case Model:
			key = part.Model
		case Agent:
			key = part.Agent
		case Day:
			key = r.Calendar.Date(spans[part.Span].Start)
		default:
			key = string(r.Area)
		}
		if key == "" {
			return nil
		}
		return []string{key}
	}
}
