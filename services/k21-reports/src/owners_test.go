// Tests of who hears of an incident (K21 LLD 2, step 4).

package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// blocked is an action of the agent that a guardian has stopped.
func blocked(action string) map[string]any {
	return map[string]any{
		"guardian": "mail", "protocol": "smtp", "reason": "token_invalid", "action": action, "agent": agent,
		"evidence": proof,
	}
}

// people returns whom an event about a notification names, and whether operations is to be told.
func people(told map[string]any) string {
	return fmt.Sprint(told["people"], " ", told["operations"])
}

func TestThoseWhoAnswerForAnAgentAreTold(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	stage.wait("the notification", func() bool { return len(traffic.told("k21.incident.consequence")) == 1 })
	told := traffic.told("k21.incident.consequence")[0]
	if people(told) != fmt.Sprint([]wire.Pseudonym{owner, deputy}, " false") || told["area"] != "works" {
		t.Errorf("told %v", told)
	}
}

func TestAToolOfTwoAreasIsAMatterOfAllItsPeople(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k11", "k11.execution.unresolved", map[string]any{"execution": some, "token": some, "tool": "mail"})
	stage.wait("the notification", func() bool { return len(traffic.told("k21.incident.consequence")) == 1 })
	told := traffic.told("k21.incident.consequence")[0]
	if people(told) != fmt.Sprint([]wire.Pseudonym{owner, deputy, outsider}, " false") || told["area"] != nil {
		t.Errorf("told %v", told)
	}
}

func TestOperationsHearsOfItWhileNobodyCanSayWhoAnswers(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.register.silence(true)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	stage.wait("the first notification", func() bool { return len(traffic.told("k21.incident.consequence")) == 1 })
	if told := traffic.told("k21.incident.consequence")[0]; people(told) != "[] true" || told["area"] != nil {
		t.Errorf("told %v", told)
	}
	stage.wait("the notice", func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "work that is due: owners")
		})
	})
	stage.register.silence(false)
	stage.wait("the second notification", func() bool { return len(traffic.told("k21.incident.consequence")) == 2 })
	told := traffic.told("k21.incident.consequence")[1]
	if people(told) != fmt.Sprint([]wire.Pseudonym{owner, deputy}, " false") || told["area"] != "works" {
		t.Errorf("told %v", told)
	}
	stage.wait("nothing is left to do", func() bool {
		return stage.count("SELECT count(*) FROM due WHERE duty = 'owners'") == 0
	})
}
