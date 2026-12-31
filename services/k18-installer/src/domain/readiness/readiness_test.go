package readiness

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTheWorstPartCounts(t *testing.T) {
	for _, each := range []struct {
		parts    []Result
		expected Result
	}{
		{nil, Unknown},
		{[]Result{Pass, Pass}, Pass},
		{[]Result{Pass, Unknown, Pass}, Unknown},
		{[]Result{Unknown, Fail, Pass}, Fail},
		{[]Result{Pass, ""}, Unknown},
		{[]Result{Pass, "ok"}, Unknown},
	} {
		if got := worst(each.parts); got != each.expected {
			t.Errorf("%q together are %q", each.parts, got)
		}
	}
}

func TestEveryItemIsThereAlsoWithoutAFinding(t *testing.T) {
	report := Report{Items: Check(t.Context(),
		func(context.Context) ByItem { return ByItem{Units: {Right("k05", "fine")}, Chain: {Right("", "fine")}} },
		func(context.Context) ByItem { return ByItem{Units: {Wrong("k09", "gone", errors.New("no such host"))}} },
		func(context.Context) ByItem { return nil },
	)}
	if len(report.Items) != len(guide) || report.Result() != Fail {
		t.Errorf("%d items with the result %s", len(report.Items), report.Result())
	}
	if failed, passed := report.With(Fail), report.With(Pass); !slices.Equal(failed, []ID{Units}) ||
		!slices.Equal(passed, []ID{Chain}) || len(report.With(Unknown)) != len(guide)-2 {
		t.Errorf("failed: %v, passed: %v", failed, passed)
	}
	for _, item := range report.Items {
		if len(item.Findings) == 0 {
			t.Errorf("%s says nothing", item.ID)
		}
		if passed := item.Result() == Pass; passed != (item.ToDo == "") {
			t.Errorf("%s with the result %s says to do %q", item.ID, item.Result(), item.ToDo)
		}
	}
}

func TestATextFitsIntoTheReport(t *testing.T) {
	seen := Wrong("k09", "a\tb\x1b[2J\u202ec", errors.New("first\nsecond \xff"))
	if seen.Text != "a b [2J c" || seen.Cause != "first; second \ufffd" {
		t.Errorf("%q because of %q", seen.Text, seen.Cause)
	}
	long := Unseen(strings.Repeat("ä", 301), strings.Repeat("b", 1000), errors.New(strings.Repeat("c", 5000)))
	for text, most := range map[string]int{long.Subject: 300, long.Text: 1000, long.Cause: 4000} {
		if got := utf8.RuneCountInString(text); got != most {
			t.Errorf("%d characters instead of %d", got, most)
		}
	}
	if !strings.HasSuffix(long.Subject, "ä…") || strings.HasSuffix(long.Text, "…") {
		t.Errorf("%q", long.Subject)
	}
}
