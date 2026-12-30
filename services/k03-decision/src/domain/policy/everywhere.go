package policy

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Everywhere applies the same rules in every area. The unit uses it with the shipped sets as long as
// areas cannot have sets of their own.
type Everywhere struct {
	Rules *Combination
}

// InForce returns the rules in force in an area.
func (e Everywhere) InForce(wire.Area) (*Combination, error) {
	return e.Rules, nil
}
