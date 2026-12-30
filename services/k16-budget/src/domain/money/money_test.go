package money_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

// What cannot be counted exactly is rounded up; everything else comes back as it was.
func TestAmountsAreExact(t *testing.T) {
	for text, want := range map[string]struct {
		amount money.Amount
		cents  string
		euros  string
	}{
		"0":            {0, "0", "0"},
		"1":            {10_000, "1", "0.01"},
		"100":          {1_000_000, "100", "1"},
		"1200000":      {money.Cents(1_200_000), "1200000", "12000"},
		"0.0001":       {1, "0.0001", "0.000001"},
		"0.00001":      {1, "0.0001", "0.000001"},
		"1e-9":         {1, "0.0001", "0.000001"},
		"12.3456":      {123_456, "12.3456", "0.123456"},
		"12.34561":     {123_457, "12.3457", "0.123457"},
		"0.1":          {1_000, "0.1", "0.001"},
		"100000000000": {1_000_000_000_000_000, "100000000000", "1000000000"},
	} {
		var amount money.Amount
		if err := json.Unmarshal([]byte(text), &amount); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		written, err := json.Marshal(amount)
		if err != nil {
			t.Fatal(err)
		}
		if amount != want.amount || string(written) != want.cents || amount.Euros() != want.euros {
			t.Errorf("%s is %d, %s cents, %s euros", text, amount, written, amount.Euros())
		}
	}
}

// The contract refuses such values before; here they are errors all the same.
func TestWhatIsNoAmount(t *testing.T) {
	for _, text := range []string{"-1", `"5"`, "true", "1e30", "[]"} {
		var amount money.Amount
		if err := json.Unmarshal([]byte(text), &amount); err == nil {
			t.Errorf("%s is read as %d", text, amount)
		}
	}
}
