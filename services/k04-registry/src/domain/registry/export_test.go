package registry

// Plus lets the tests add months to a day.
func (d Day) Plus(months int) Day { return d.plus(months) }
