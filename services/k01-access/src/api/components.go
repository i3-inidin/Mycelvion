// Which component answers which operation of k01.api.v1 (K01 LLD part 4, 1.1).

package api

import (
	"maps"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
)

// Components are the components that answer people through K01. Where they are is a setting of the unit.
var Components = []client.Provider{
	{Workload: "k04", Contract: contract.MustLoad(registryText), Timeout: passTime},
	{Workload: "k05", Contract: contract.MustLoad(assistantText), Timeout: patience},
	{Workload: "k09", Contract: contract.MustLoad(knowledgeText), Timeout: passTime},
	{Workload: "k11", Contract: contract.MustLoad(actionText), Timeout: passTime},
	{Workload: "k12", Contract: contract.MustLoad(experienceText), Timeout: passTime},
	// Without an answer of K14 nobody can say what is halted.
	{Workload: "k14", Contract: halt.Contract, Timeout: passTime, Failure: "halted.halt_state"},
	{Workload: "k16", Contract: contract.MustLoad(budgetText), Timeout: passTime},
	{Workload: "k17", Contract: contract.MustLoad(privacyText), Timeout: passTime},
	{Workload: "k21", Contract: contract.MustLoad(incidentsText), Timeout: passTime},
}

// passedTo has for every component the operations that it answers as they come in, each with the name that
// it has there.
var passedTo = map[string]map[string]string{
	"k04": {"agentDirectory": "listDirectory"},
	"k05": {
		"listConversations": "listConversations", "getConversation": "getConversation",
		"deleteConversation": "deleteConversation", "giveFeedback": "giveFeedback",
	},
	"k09": {"search": "retrieve", "cite": "getPassage"},
	"k11": {
		"myReferrals": "listApprovals", "decideMyReferral": "decideReferral",
		"listUnresolved": "listUnresolved", "getExecution": "getExecution", "resolveExecution": "resolveExecution",
	},
	"k12": {
		"myMemory": "listMyMemory", "remember": "addInstruction",
		"changeMemory": "changeMyEntry", "forget": "deleteMyEntry",
	},
	"k16": {"myBudgets": "listBudgets"},
	"k17": {
		"myPrivacyRequests": "listRequests", "privacyRequest": "openRequest", "getPrivacyRequest": "getRequest",
		"getPrivacyExport": "getExport", "getPrivacyProof": "getProofPackage",
	},
	"k21": {
		"reportBehaviour": "reportBehaviour", "listObligations": "listObligations",
		"listIncidents": "listIncidents", "getIncident": "getIncident",
		"updateIncident": "updateIncident", "revalidateIncident": "revalidateIncident",
	},
}

// always has what a component is told, whatever the request says: somebody who may see all budgets of the
// area gets only their own here.
var always = map[string]url.Values{"myBudgets": {"mine": {"true"}}}

// answered returns the handlers for what people ask: almost everything another component answers.
func answered(services Services) server.Handlers {
	handlers := readers(services.Messages, services.Sessions)
	maps.Copy(handlers, (&assistantWay{services.Components["k05"]}).handlers())
	halts := &haltsWay{services.Components["k14"], services.Agents, services.Components["k04"]}
	maps.Copy(handlers, halts.handlers())
	for component, operations := range passedTo {
		for operation, there := range operations {
			handlers[operation] = way{
				calls: services.Components[component], component: component, operation: there,
				always: always[operation],
			}.pass
		}
	}
	return handlers
}
