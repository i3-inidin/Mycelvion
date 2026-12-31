package openid

import (
	"testing"
	"time"
)

// K01 must not put a value of its own in the place of one that K02 has not given.
func TestK01KnowsFromK02HowLongASessionWaits(t *testing.T) {
	for _, each := range []struct {
		seconds int
		wanted  time.Duration
	}{{300, 5 * time.Minute}, {1800, 30 * time.Minute}, {0, 0}, {299, 0}, {1801, 0}} {
		if found, err := waiting(each.seconds); found != each.wanted || (err == nil) != (each.wanted > 0) {
			t.Errorf("%d seconds: %s, %v", each.seconds, found, err)
		}
	}
}
