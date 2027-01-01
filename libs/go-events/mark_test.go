// Tests of how somebody finds out which rights the server has.

package events_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// A server that nobody has told to read its new configuration still has the rights of other units.
func TestTheServerShowsForWhichUnitsItsRightsAre(t *testing.T) {
	both, turned := halt, halt
	both.Watches = []transport.Follow{{Provider: chain, Subject: state}, {Provider: chain, Subject: checkpoints}}
	turned.Watches = []transport.Follow{{Provider: chain, Subject: checkpoints}, {Provider: chain, Subject: state}}
	running := eventstest.Start(t, servicetest.New(t), acceptor, both)
	for name, each := range map[string]struct {
		units    []transport.Unit
		expected transport.State
	}{
		"the same units":         {[]transport.Unit{acceptor, both}, transport.Right},
		"in another order":       {[]transport.Unit{turned, acceptor}, transport.Right},
		"a unit has gone":        {[]transport.Unit{acceptor}, transport.Different},
		"a unit has less rights": {[]transport.Unit{acceptor, halt}, transport.Different},
	} {
		item, err := transport.CheckRights(t.Context(), running.Connect(t, setup).Conn(),
			transport.Server{Installation: "test", Administrator: setup}, each.units)
		if err != nil || item.State != each.expected {
			t.Errorf("%s: %s, %v", name, item, err)
		}
	}
}
