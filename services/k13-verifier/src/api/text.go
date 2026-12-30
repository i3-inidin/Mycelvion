// Package api writes the report of a check for people. What the program returns to another program is the
// result alone (see the README).
package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/verification"
)

// results are the last lines of a report.
var results = map[verification.Result]string{
	verification.NotValid: "NOT VALID. Do not rely on this package.",
	verification.Incomplete: "NOT COMPLETELY CHECKED. Nothing is wrong so far, but see above what was not checked. " +
		"The option -help says what you can name.",
	verification.Valid: "VALID. Everything in the package was checked, and nothing is wrong with it.",
}

// Text returns a report as a text.
func Text(report *verification.Report) string {
	var text strings.Builder
	if about := report.Package; about.ID != "" {
		fmt.Fprintf(&text, "Package %s of the installation %s, made %s\n", about.ID, about.Installation, about.Created)
		fmt.Fprintf(&text, "Asked for: %s\n", selection(about.Selection))
	}
	for _, epoch := range report.Epochs {
		write(&text, epoch)
	}
	if len(report.Keys) > 0 {
		text.WriteString("\nSigned with the keys\n")
	}
	for _, key := range report.Keys {
		fmt.Fprintf(&text, "  %s, %s, thumbprint %s\n", key.Name, key.Algorithm, key.Thumbprint)
	}
	list(&text, "Wrong", report.Faults)
	list(&text, "Not checked", report.Unchecked)
	list(&text, "A package like this one does not show", report.Limits)
	fmt.Fprintf(&text, "\n%s\n", results[report.Result()])
	return text.String()
}

// write writes what the package has of an epoch.
func write(text *strings.Builder, epoch *verification.Epoch) {
	fmt.Fprintf(text, "\nEpoch %d\n", epoch.Number)
	if restore := epoch.Restore; restore != nil {
		fmt.Fprintf(text, "  began after a restore (%s) that lost the entries %d to %d of the epoch before\n",
			restore.Reason, restore.LostFrom, restore.LostTo)
	}
	fmt.Fprintf(text, "  checkpoints: %d, the last one over %d entries", epoch.Checkpoints, epoch.Size)
	if epoch.Lost > 0 {
		fmt.Fprintf(text, ", and %d over entries that were lost", epoch.Lost)
	}
	fmt.Fprintf(text, "\n  entries: %d", epoch.Entries)
	if epoch.Entries > 0 {
		fmt.Fprintf(text, ", numbers %d to %d, %s", epoch.FirstEntry, epoch.LastEntry, ranges(epoch.Ranges))
	}
	fmt.Fprintf(text, "\n  time stamps: %d", epoch.Stamps.Count)
	if stamps := epoch.Stamps; !stamps.Last.IsZero() {
		fmt.Fprintf(text, ", from %s to %s, by %s", stamps.First.Format(time.RFC3339), stamps.Last.Format(time.RFC3339),
			strings.Join(stamps.Authorities, " and "))
		fmt.Fprintf(text, "\n  existed at the last time stamp: %d entries", stamps.Size)
	}
	text.WriteString("\n")
	for _, gap := range epoch.Gaps.Texts {
		fmt.Fprintf(text, "  no time stamps %s\n", gap)
	}
	more(text, epoch.Gaps.More)
}

// selection says what the package was asked for.
func selection(asked auditpackage.Selection) string {
	if asked.Everything() {
		return "the whole evidence chain"
	}
	var parts []string
	if asked.Run != "" {
		parts = append(parts, fmt.Sprintf("run %s", asked.Run))
	}
	if asked.Area != "" {
		parts = append(parts, fmt.Sprintf("area %s", asked.Area))
	}
	if !asked.From.IsZero() {
		parts = append(parts, fmt.Sprintf("from %s", asked.From))
	}
	if !asked.To.IsZero() {
		parts = append(parts, fmt.Sprintf("before %s", asked.To))
	}
	return strings.Join(parts, ", ")
}

// ranges says whether entries are left out between the first and the last one.
func ranges(count int) string {
	if count == 1 {
		return "none left out between them"
	}
	return fmt.Sprintf("with others left out in %d places", count-1)
}

// list writes sentences under a heading.
func list(text *strings.Builder, heading string, sentences verification.List) {
	if len(sentences.Texts) == 0 {
		return
	}
	fmt.Fprintf(text, "\n%s\n", heading)
	for _, sentence := range sentences.Texts {
		fmt.Fprintf(text, "  - %s\n", sentence)
	}
	more(text, sentences.More)
}

// more says that a list was cut.
func more(text *strings.Builder, count int) {
	if count > 0 {
		fmt.Fprintf(text, "  - and %d more\n", count)
	}
}
