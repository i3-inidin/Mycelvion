// Tests of what only sessions of mode test have in the database.

package postgres_test

import (
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestACaseAndItsErrorAreKept(t *testing.T) {
	stage := open(t)
	about := session.Case{TestRun: wire.NewID(), Name: "late-order", Repetition: 3, Model: "large-3"}
	made := stage.starts(asTest, func(start *session.Start) { start.Case = &about })
	changed := stage.changes(made.ID, func(changed *session.Session) error {
		changed.Break("k10.unavailable.providers", stage.now())
		return nil
	})
	found, err := stage.ByID(t.Context(), made.ID)
	if err != nil || !reflect.DeepEqual(found, changed) {
		t.Fatalf("%+v\nbecame\n%+v, %v", changed, found, err)
	}
	if *found.Case != about || found.Error != "k10.unavailable.providers" || found.EndReason != session.Failed {
		t.Errorf("%+v, %q, %s", found.Case, found.Error, found.EndReason)
	}
}
