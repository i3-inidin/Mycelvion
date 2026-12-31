// Package api has the contracts of K01 and answers for them at both of its doors.
package api

import (
	_ "embed"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
)

var (
	//go:embed generated/k01.api.v1.json
	apiText []byte
	//go:embed generated/k01.internal.v1.json
	internalText []byte
	//go:embed generated/k01.web.v1.json
	webText []byte
	//go:embed generated/k01.errors.v1.json
	errorsText []byte
	//go:embed generated/k02.scim.v1.json
	directoryText []byte
	//go:embed generated/k04.registry.v1.json
	registryText []byte
	//go:embed generated/k05.assistant.v1.json
	assistantText []byte
	//go:embed generated/k09.retrieval.v1.json
	knowledgeText []byte
	//go:embed generated/k11.action.v1.json
	actionText []byte
	//go:embed generated/k12.experience.v1.json
	experienceText []byte
	//go:embed generated/k16.budget.v1.json
	budgetText []byte
	//go:embed generated/k17.privacy.v1.json
	privacyText []byte
	//go:embed generated/k21.incidents.v1.json
	incidentsText []byte
)

var (
	// API is the contract k01.api.v1, for the web application and for people's own programs.
	API = contract.MustLoad(apiText)
	// Internal is the contract k01.internal.v1, for the other components only.
	Internal = contract.MustLoad(internalText)
	// Web is the contract k01.web.v1, the sessions of the web application.
	Web = contract.MustLoad(webText)
	// Identity has the operations of K02 that browsers and the customer's IDM reach through K01.
	Identity = tokens.Contract.Derive(func(operation *contract.Operation) bool {
		return slices.Contains([]string{"authorize", "callback", "clientKeys"}, operation.ID)
	})
	// Directory is the contract of K02 with which the customer's IDM brings its people through K01.
	Directory = contract.MustLoad(directoryText)
	// Catalogue has every error K01 can return.
	Catalogue = problem.MustLoad("k01", errorsText)
)
