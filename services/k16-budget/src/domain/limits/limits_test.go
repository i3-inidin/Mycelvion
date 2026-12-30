package limits_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
)

// mail is an action of Anna's agent.
func mail(recipients ...string) limits.Action {
	return limits.Action{
		Quantities: map[string]int64{"mail.day": 1}, Principal: "p-anna", Agent: "a-mail",
		Values: map[limits.Key][]string{limits.Recipient: recipients},
	}
}

// by is a limit with the given keys.
func by(keys ...limits.Key) limits.Limit {
	return limits.Limit{ID: "0197", Area: "sales", Name: "mail.day", Unit: limits.Count, Maximum: 3, Key: keys}
}

// members returns the counters in which an action counts.
func members(t *testing.T, action limits.Action, limit limits.Limit) []string {
	t.Helper()
	shares, err := action.Shares([]limits.Limit{limit})
	if err != nil {
		t.Fatal(err)
	}
	found := make([]string, len(shares))
	for index, share := range shares {
		found[index] = share.Member
	}
	return found
}

// Whoever is meant has one counter, however the address is written, and somebody else another one.
func TestWhatHasACounterOfItsOwn(t *testing.T) {
	first := members(t, mail("Dana@Example.org"), by(limits.Recipient))
	again := members(t, mail("dana@example.org", "DANA@example.org"), by(limits.Recipient))
	if len(first) != 1 || !slices.Equal(first, again) {
		t.Error("the same recipient has two counters")
	}
	if found := members(t, mail("dana@example.org", "eli@example.org"), by(limits.Recipient)); len(found) != 2 {
		t.Errorf("two recipients have %d counters", len(found))
	}
	other := mail("dana@example.org")
	other.Agent = "a-other"
	if slices.Equal(first, members(t, other, by(limits.Agent, limits.Recipient))) {
		t.Error("limits by recipient and by agent and recipient share a counter")
	}
	if !slices.Equal(members(t, other, by()), []string{""}) {
		t.Error("a limit for the area has more than one counter")
	}
	both := members(t, mail("dana@example.org"), by(limits.Agent, limits.Recipient))
	if slices.Equal(both, members(t, other, by(limits.Agent, limits.Recipient))) {
		t.Error("two agents share a counter")
	}
}

// A counter about a person names that person, so that it can be found when the person asks for it.
func TestCountersAboutAPerson(t *testing.T) {
	for person, limit := range map[string]limits.Limit{"p-anna": by(limits.Principal), "": by(limits.Agent)} {
		shares, err := mail().Shares([]limits.Limit{limit})
		if err != nil || len(shares) != 1 || shares[0].Person != person || shares[0].Quantity != 1 {
			t.Errorf("shares %+v, %v", shares, err)
		}
	}
}

func TestActionsThatCannotBeCounted(t *testing.T) {
	if _, err := mail().Shares([]limits.Limit{by(limits.Recipient)}); !errors.Is(err, limits.ErrIncomplete) {
		t.Errorf("a mail to nobody: %v", err)
	}
	many := mail()
	for number := range 40 {
		many.Values[limits.Recipient] = append(many.Values[limits.Recipient], fmt.Sprint(number))
		many.Values[limits.Target] = append(many.Values[limits.Target], fmt.Sprint(number))
	}
	_, err := many.Shares([]limits.Limit{by(limits.Recipient, limits.Target)})
	if !errors.Is(err, limits.ErrTooMany) {
		t.Errorf("1,600 counters for one action: %v", err)
	}
}

// A recipient has its domain, so a key with both would count nothing else than one with the recipient.
func TestKeysOfALimit(t *testing.T) {
	both := by(limits.Recipient, limits.Tool, limits.RecipientDomain)
	if err := both.Check(); !errors.Is(err, limits.ErrKey) {
		t.Errorf("a key with recipient and domain: %v", err)
	}
	if err := by(limits.Agent, limits.RecipientDomain).Check(); err != nil {
		t.Error(err)
	}
}

func TestVerdict(t *testing.T) {
	share := limits.Share{Limit: by(), Quantity: 2}
	if !share.Fits(1, 0) || share.Fits(1, 1) {
		t.Error("three in a day are not three")
	}
	verdict := limits.Verdict{Full: []string{"mail.day"}, Undefined: []string{"mail.hour", "a.limit"}}
	if verdict.Allows() || !slices.Equal(verdict.Denying(), []string{"a.limit", "mail.day", "mail.hour"}) {
		t.Errorf("denied by %v", verdict.Denying())
	}
	if !(limits.Verdict{}).Allows() {
		t.Error("nothing denies, but the action may not take place")
	}
}
