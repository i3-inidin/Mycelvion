// Package money counts costs exactly, in whole millionths of a euro (K16 LLD 2.1): a cent has 10,000
// of them, so that the cost of a single model call counts.
package money

import (
	"fmt"
	"math/big"
	"strings"
)

const (
	perCent = 10_000
	// centPlaces and euroPlaces are the decimals an amount can have in cents and in euros.
	centPlaces, euroPlaces = 4, 6
)

// Amount is an amount of money in steps of 0.0001 cent.
type Amount int64

// Cents returns an amount of whole cents.
func Cents(whole int64) Amount {
	return Amount(whole * perCent)
}

// MarshalJSON writes the amount in cents, as k16.budget.v1 has it.
func (a Amount) MarshalJSON() ([]byte, error) {
	return []byte(a.decimal(perCent, centPlaces)), nil
}

// UnmarshalJSON reads an amount in cents. Less than a step counts as a whole one, so that no cost is
// lost.
func (a *Amount) UnmarshalJSON(text []byte) error {
	cents, valid := new(big.Rat).SetString(string(text))
	if !valid || cents.Sign() < 0 {
		return fmt.Errorf("%.40q is not an amount in cents", text)
	}
	steps := cents.Mul(cents, big.NewRat(perCent, 1))
	whole, rest := new(big.Int).QuoRem(steps.Num(), steps.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		whole.Add(whole, big.NewInt(1))
	}
	if !whole.IsInt64() {
		return fmt.Errorf("%.40q is more than can be counted", text)
	}
	*a = Amount(whole.Int64())
	return nil
}

// Euros writes the amount in euros.
func (a Amount) Euros() string {
	return a.decimal(100*perCent, euroPlaces)
}

// decimal writes the amount in a unit that has so many steps, without zeros at the end.
func (a Amount) decimal(steps int64, places int) string {
	text := big.NewRat(int64(a), steps).FloatString(places)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}
