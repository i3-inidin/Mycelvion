package checks

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

func TestAFailedCheckNamesItsCalls(t *testing.T) {
	first, second := callctx.NewCall("operations"), callctx.NewCall("operations")
	began, reason := time.Now(), errors.New("status 503")
	err := errors.Join(
		fmt.Errorf("k16-budget: %w", blamed(reason, "halted as k05", first, began)),
		errors.New("a fault without a call"),
		errors.Join(blamed(nil, "charge", first, began), blamed(reason, "charge as k10", second, began)),
	)
	found := Failed(err)
	if len(found) != 2 || !errors.Is(err, reason) {
		t.Fatalf("%v names the calls %+v", err, found)
	}
	if found[0].Trace != first.Trace.ID || found[1].Run != string(second.Run) || found[1].Name != "charge as k10" {
		t.Errorf("the calls are %+v", found)
	}
	if found[0].Ended.Before(found[0].Began) {
		t.Errorf("the call ended before it began: %+v", found[0])
	}
}
