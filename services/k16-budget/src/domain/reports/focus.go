// The FOCUS export (K16 LLD 4.2).

package reports

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// columns are the columns of the export in their order: those of the FinOps FOCUS 1.5 dataset Cost and
// Usage that K16 can fill, and its own ones, which begin with x_.
var columns = []string{
	"BillingAccountId", "BillingAccountName", "BillingPeriodStart", "BillingPeriodEnd",
	"ChargePeriodStart", "ChargePeriodEnd", "BillingCurrency",
	"BilledCost", "EffectiveCost", "ListCost", "ContractedCost",
	"ChargeCategory", "ChargeClass", "ChargeDescription",
	"ServiceCategory", "ServiceName", "ServiceProviderName", "HostProviderName", "InvoiceIssuerName",
	"PricingQuantity", "PricingUnit",
	"x_GroupIds", "x_TaskType", "x_Calls", "x_InputTokens", "x_OutputTokens",
}

// charge is a line of the export. Its key is the task type; the merged one has no groups.
type charge struct {
	Row

	groups []string
}

// Table returns the lines of the export, the names of the columns first.
func (r Report) Table(parts []Part) ([][]string, error) {
	table := [][]string{columns}
	for index, span := range r.Spans() {
		month := slices.DeleteFunc(slices.Clone(parts), func(part Part) bool { return part.Span != index })
		for _, each := range r.charges(month) {
			line, err := r.write(span, each)
			if err != nil {
				return nil, err
			}
			table = append(table, line)
		}
	}
	return table, nil
}

// charges returns the lines of a month. What has too few people behind it is in the last one.
func (r Report) charges(month []Part) []charge {
	cell := func(part Part) string { return fmt.Sprintf("%s %q", part.Task, part.Groups) }
	sums, rest := merge(month, func(part Part) []string { return []string{cell(part)} }, r.Least)
	var found []charge
	for _, part := range month {
		if sum, waits := sums[cell(part)]; waits {
			found = append(found, charge{Row{Key: part.Task, Sum: sum}, part.Groups})
			delete(sums, cell(part))
		}
	}
	if rest != nil {
		found = append(found, charge{Row{Key: Other, Merged: true, Sum: *rest}, nil})
	}
	return found
}

// write writes a line in the order of the columns. K16 issues no invoice, so nothing is billed.
func (r Report) write(span periods.Period, each charge) ([]string, error) {
	groups, err := json.Marshal(each.groups)
	if err != nil {
		return nil, fmt.Errorf("groups of a charge: %w", err)
	}
	description := "Model calls of the task type " + each.Key
	if each.Merged {
		description = "Model calls with too few people behind them"
	}
	month, cost := r.Calendar.At(periods.Month, span.Start), each.Cost.Euros()
	return []string{
		string(r.Area), "", stamp(month.Start), stamp(month.End),
		stamp(span.Start), stamp(span.End), "EUR",
		"0", cost, cost, cost,
		"Usage", "", description,
		"AI and Machine Learning", "Model gateway", "Mycelvion", "", "Mycelvion",
		"", "",
		string(groups), each.Key,
		strconv.FormatInt(each.Calls, 10), strconv.FormatInt(each.Input, 10), strconv.FormatInt(each.Output, 10),
	}, nil
}

// stamp writes a time as FOCUS wants it, in UTC.
func stamp(moment time.Time) string {
	return moment.UTC().Format(time.RFC3339)
}
