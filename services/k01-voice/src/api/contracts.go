// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k01.voice-lines.v1.json
	voiceLinesText []byte
	//go:embed generated/k01.voice.v1.json
	voiceText []byte
	//go:embed generated/k01.errors.v1.json
	errorsText []byte
)

var (
	// VoiceLines is the contract k01.voice-lines.v1.
	VoiceLines = contract.MustLoad(voiceLinesText)
	// Voice is the contract k01.voice.v1.
	Voice = contract.MustLoad(voiceText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k01", errorsText)
)
