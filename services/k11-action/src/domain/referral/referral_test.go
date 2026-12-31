package referral

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// noon is the time in these tests.
var noon = time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)

// paid is an action that a person decides about.
var paid = Bound{
	Params: wire.SHA256([]byte("paid")), Action: "payment.create", Tool: "erp-payments@3.2.0", Target: "erp:company-01",
	Area: "finance", Purpose: "invoice.pay", Principal: "p-anna", Agent: "a-clerk",
}

func TestAConfirmationIsBoundToEveryValue(t *testing.T) {
	rules := []string{"default.payment.second-person@1"}
	confirmed := Referral{Bound: paid, Rules: rules, State: Confirmed, Expires: noon.Add(time.Minute)}
	if covered := confirmed.Covers(paid, noon); !slices.Equal(covered, rules) {
		t.Fatalf("it covers %q", covered)
	}
	changes := map[string]func(bound *Bound){
		"parameters": func(bound *Bound) { bound.Params = wire.SHA256([]byte("more")) },
		"action":     func(bound *Bound) { bound.Action = "payment.approve" },
		"tool":       func(bound *Bound) { bound.Tool = "erp-payments@3.2.1" },
		"target":     func(bound *Bound) { bound.Target = "erp:company-02" },
		"area":       func(bound *Bound) { bound.Area = "sales" },
		"purpose":    func(bound *Bound) { bound.Purpose = "invoice.check" },
		"principal":  func(bound *Bound) { bound.Principal = "p-ben" },
		"agent":      func(bound *Bound) { bound.Agent = "" },
	}
	for name, change := range changes {
		other := paid
		change(&other)
		if covered := confirmed.Covers(other, noon); len(covered) != 0 {
			t.Errorf("another %s is covered by %q", name, covered)
		}
	}
}

func TestOnlyAConfirmationThatIsNotOverCounts(t *testing.T) {
	for _, state := range []State{Pending, Rejected, Expired} {
		other := Referral{Bound: paid, Rules: []string{"r@1"}, State: state, Expires: noon.Add(time.Minute)}
		if covered := other.Covers(paid, noon); len(covered) != 0 {
			t.Errorf("a referral that is %s covers %q", state, covered)
		}
	}
	over := Referral{Bound: paid, Rules: []string{"r@1"}, State: Confirmed, Expires: noon}
	if covered := over.Covers(paid, noon); len(covered) != 0 || over.At(noon).State != Expired {
		t.Errorf("a confirmation that is over covers %q and is %s", covered, over.At(noon).State)
	}
}

func TestAWaitingReferralAsksForItsRulesOnly(t *testing.T) {
	waiting := Referral{Bound: paid, Rules: []string{"a@1", "b@1"}, State: Pending, Expires: noon.Add(time.Minute)}
	if !waiting.Asks(paid, []string{"a@1", "b@1"}, noon) {
		t.Error("it does not ask for its own rules")
	}
	if waiting.Asks(paid, []string{"a@1"}, noon) || waiting.Asks(paid, []string{"a@1", "b@1"}, noon.Add(time.Minute)) {
		t.Error("it asks for other rules, or after its time")
	}
}
