// The report for people.

package api

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// results say what the result of a report means, in the order in which people look for them.
var results = []struct {
	result  readiness.Result
	meaning string
}{
	{readiness.Fail, "Something is wrong or missing"},
	{readiness.Unknown, "Nothing wrong was seen, but not everything could be looked at"},
	{readiness.Pass, "Everything was seen and is right"},
}

// Text returns a report as a text.
func Text(report readiness.Report) string {
	var text strings.Builder
	fmt.Fprintf(&text, "Readiness of the installation %s\nRun %s, %s to %s, program %s\n",
		report.Installation, report.Run, report.Started.UTC().Format(time.RFC3339),
		report.Completed.UTC().Format(time.RFC3339), report.Program)
	for _, item := range report.Items {
		fmt.Fprintf(&text, "\n%-7s  %s  %s\n", item.Result(), item.ID, item.Title)
		for _, finding := range item.Findings {
			write(&text, finding)
		}
		if item.ToDo != "" {
			fmt.Fprintf(&text, "  to do    %s%s\n", item.ToDo, steps(item.Steps))
		}
	}
	text.WriteString("\n")
	for _, each := range results {
		if items := report.With(each.result); len(items) > 0 {
			fmt.Fprintf(&text, "%-7s  %s\n", each.result, names(items))
		}
	}
	for _, each := range results {
		if each.result == report.Result() {
			fmt.Fprintf(&text, "\nResult: %s. %s.\n", each.result, each.meaning)
		}
	}
	return text.String()
}

// write writes a finding and, below it, its exact cause.
func write(text *strings.Builder, finding readiness.Finding) {
	fmt.Fprintf(text, "  %-7s  ", finding.Result)
	if finding.SeenBy == readiness.Person {
		text.WriteString("confirmed by a person: ")
	}
	if finding.Subject != "" {
		fmt.Fprintf(text, "%s: ", finding.Subject)
	}
	fmt.Fprintf(text, "%s\n", finding.Text)
	if finding.Cause != "" {
		fmt.Fprintf(text, "           %s\n", finding.Cause)
	}
}

// steps says where the installation guide describes what to do.
func steps(numbers []int) string {
	if len(numbers) == 0 {
		return " (guide, section 1)"
	}
	texts := make([]string, len(numbers))
	for index, number := range numbers {
		texts[index] = strconv.Itoa(number)
	}
	return " (guide, step " + strings.Join(texts, ", ") + ")"
}

// names returns the names of items in one line.
func names(items []readiness.ID) string {
	texts := make([]string, len(items))
	for index, id := range items {
		texts[index] = string(id)
	}
	return strings.Join(texts, ", ")
}
