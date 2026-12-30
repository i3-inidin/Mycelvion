package reports_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// rules returns the settings of an installation in Berlin, where a row needs three people.
func rules(t *testing.T) reports.Rules {
	t.Helper()
	calendar, err := periods.In("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return reports.Rules{Calendar: calendar, Least: 3}
}

// at reads a moment in UTC.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// about returns the report about the area sales between two moments, asked at noon on 30 March 2026.
func about(t *testing.T, by reports.Attribute, from, to string) reports.Report {
	t.Helper()
	found, err := rules(t).About("sales", by, at(t, from), at(t, to), at(t, "2026-03-30 10:00"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A report has whole days on the clock of the installation, and ends with the running month.
func TestDaysOfAReport(t *testing.T) {
	for name, test := range map[string]struct{ from, to, start, end string }{
		"a moment of a day": {"2026-03-28 23:30", "2026-03-28 23:31", "2026-03-28 23:00", "2026-03-29 22:00"},
		"until midnight":    {"2026-03-27 23:00", "2026-03-28 23:00", "2026-03-27 23:00", "2026-03-28 23:00"},
		"as long as usage is kept, and longer": {
			"2025-02-27 23:00", "2026-07-01 00:00", "2025-02-27 23:00", "2026-03-31 22:00",
		},
	} {
		days := about(t, reports.Area, test.from, test.to).Days
		if !days.Start.Equal(at(t, test.start)) || !days.End.Equal(at(t, test.end)) {
			t.Errorf("%s: from %s until %s", name, days.Start, days.End)
		}
	}
}

// What cannot be reported completely is refused.
func TestNoReport(t *testing.T) {
	now := at(t, "2026-03-30 10:00")
	for name, test := range map[string]struct{ from, to string }{
		"backwards":              {"2026-03-28 12:00", "2026-03-27 12:00"},
		"an empty time":          {"2026-03-28 12:00", "2026-03-28 12:00"},
		"usage no longer there":  {"2025-02-27 22:59", "2026-03-28 12:00"},
		"nothing but the future": {"2026-03-30 22:00", "2026-04-30 22:00"},
	} {
		_, err := rules(t).About("sales", reports.Area, at(t, test.from), at(t, test.to), now)
		if !errors.Is(err, reports.ErrRange) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// field is usage of the field staff on the first day of a report for so many cents.
func field(cents int64, people string) reports.Part {
	return reports.Part{
		Groups: []string{"g-all", "g-field"}, Task: "answer", Model: "small", Agent: "a-offers",
		People: strings.Fields(people),
		Sum:    reports.Sum{Cost: money.Cents(cents), Calls: 1, Input: 10, Output: 5},
	}
}

// Every attribute has its rows, and what has no value is in the merged one.
func TestRowsByAttribute(t *testing.T) {
	bare := reports.Part{Span: 1, Task: "answer", People: []string{"d", "e", "f"}, Sum: field(1, "").Sum}
	for by, wanted := range map[reports.Attribute]string{
		reports.Area:  "[sales 3 false]",
		reports.Group: "[g-all 2 false] [g-field 2 false] [other 1 true]",
		reports.Task:  "[answer 3 false]",
		reports.Model: "[small 2 false] [other 1 true]",
		reports.Agent: "[a-offers 2 false] [other 1 true]",
		reports.Day:   "[2026-03-28 2 false] [2026-03-29 1 false]",
	} {
		report := about(t, by, "2026-03-28 12:00", "2026-03-29 12:00")
		var found []string
		for _, row := range report.Rows([]reports.Part{field(2, "a b c"), bare}) {
			found = append(found, fmt.Sprint([]any{row.Key, int64(row.Cost / money.Cents(1)), row.Merged}))
		}
		if line := strings.Join(found, " "); line != wanted {
			t.Errorf("by %s: %s instead of %s", by, line, wanted)
		}
	}
	few := about(t, reports.Area, "2026-03-28 12:00", "2026-03-29 12:00").Rows([]reports.Part{field(2, "a")})
	if len(few) != 1 || few[0].Key != "sales" || few[0].Merged {
		t.Errorf("the sum of the area: %+v", few)
	}
}

// columnsOfTheDesign are the columns of K16 LLD 4.2.
var columnsOfTheDesign = []string{
	"BillingAccountId", "BillingAccountName", "BillingPeriodStart", "BillingPeriodEnd", "ChargePeriodStart",
	"ChargePeriodEnd", "BillingCurrency", "BilledCost", "EffectiveCost", "ListCost", "ContractedCost",
	"ChargeCategory", "ChargeClass", "ChargeDescription", "ServiceCategory", "ServiceName",
	"ServiceProviderName", "HostProviderName", "InvoiceIssuerName", "PricingQuantity", "PricingUnit",
	"x_GroupIds", "x_TaskType", "x_Calls", "x_InputTokens", "x_OutputTokens",
}

// The FOCUS export has a line per month, groups and task type, and one for what has too few people.
func TestFocus(t *testing.T) {
	report := about(t, reports.Focus, "2026-02-10 12:00", "2026-03-20 12:00")
	alone := field(4, "a b")
	alone.Task, alone.Groups = "extract", nil
	later := field(7, "a b c d")
	later.Span = 1
	table, err := report.Table([]reports.Part{field(2, "a b c"), alone, field(1, "d"), later})
	if err != nil {
		t.Fatal(err)
	}
	const line = "sales||%s|EUR|0|%s|Usage||%s|" +
		"AI and Machine Learning|Model gateway|Mycelvion||Mycelvion|||%s"
	wanted := []string{
		strings.Join(columnsOfTheDesign, "|"),
		fmt.Sprintf(line, "2026-01-31T23:00:00Z|2026-02-28T23:00:00Z|2026-02-09T23:00:00Z|2026-02-28T23:00:00Z",
			"0.07|0.07|0.07", "Model calls with too few people behind them", "[]|other|3|30|15"),
		fmt.Sprintf(line, "2026-02-28T23:00:00Z|2026-03-31T22:00:00Z|2026-02-28T23:00:00Z|2026-03-20T23:00:00Z",
			"0.07|0.07|0.07", "Model calls of the task type answer", `["g-all","g-field"]|answer|1|10|5`),
	}
	if len(table) != len(wanted) {
		t.Fatalf("the table: %q", table)
	}
	for index, each := range wanted {
		if found := strings.Join(table[index], "|"); found != each {
			t.Errorf("line %d:\n%s\ninstead of\n%s", index, found, each)
		}
	}
}
