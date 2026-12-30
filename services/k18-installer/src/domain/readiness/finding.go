// Package readiness holds what a readiness check finds out about an installation (K18 LLD 5.5): every item of
// the installation guide with its findings. What the check could not see is unknown and never counts as passed.
package readiness

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Result says how something stands.
type Result string

// The results of a finding, of an item and of a report. Whatever else stands there, or nothing, is Unknown.
const (
	// Pass means that everything that belongs to it was seen and is right.
	Pass Result = "pass"
	// Fail means that something is wrong or missing.
	Fail Result = "fail"
	// Unknown means that nothing wrong was seen, but that not everything could be looked at.
	Unknown Result = "unknown"
)

// worst returns the result of something that has several parts. Without any part nothing was seen.
func worst(parts []Result) Result {
	switch {
	case slices.Contains(parts, Fail):
		return Fail
	case len(parts) == 0 || slices.ContainsFunc(parts, func(each Result) bool { return each != Pass }):
		return Unknown
	default:
		return Pass
	}
}

// Witness says who has seen something.
type Witness string

// Who has seen something.
const (
	// Program is the check itself.
	Program Witness = "check"
	// Person is somebody who has confirmed what no program can see.
	Person Witness = "person"
)

// The longest texts a report takes (contract k18.readiness.v1), in characters.
const (
	longestText    = 1000
	longestSubject = 300
	longestCause   = 4000
)

// Finding is one thing that somebody has seen, or the reason why nothing was seen.
type Finding struct {
	Result Result
	SeenBy Witness
	// Text says it in plain words.
	Text string
	// Subject is what it is about, e.g. the name of a unit. It can be empty.
	Subject string
	// Cause is the exact error, for whoever has to mend it. It can be empty.
	Cause string
}

// Right is a finding about something that is as it has to be.
func Right(subject, text string) Finding {
	return found(Pass, subject, text, nil)
}

// Wrong is a finding about something that is wrong or missing. There may be no cause.
func Wrong(subject, text string, cause error) Finding {
	return found(Fail, subject, text, cause)
}

// Unseen is a finding about something that the check could not look at. There may be no cause.
func Unseen(subject, text string, cause error) Finding {
	return found(Unknown, subject, text, cause)
}

// found returns a finding of the check that fits into a report.
func found(result Result, subject, text string, cause error) Finding {
	made := Finding{
		Result: result, SeenBy: Program, Text: line(text, longestText), Subject: line(subject, longestSubject),
	}
	if cause != nil {
		made.Cause = line(cause.Error(), longestCause)
	}
	return made
}

// line makes a text fit into a report. It gets one line without anything that a terminal would obey, because
// part of it can come from somebody who answers in the place of a unit.
func line(text string, most int) string {
	text = strings.Map(func(each rune) rune {
		if unicode.IsPrint(each) {
			return each
		}
		return ' '
	}, strings.ReplaceAll(text, "\n", "; "))
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most-1]) + "…"
}
