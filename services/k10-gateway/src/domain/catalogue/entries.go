// Package catalogue has what K10 chooses models by: providers, models with their quality results, and
// the routing rules of the areas (K10 LLD 5). It checks every change and does no I/O itself.
package catalogue

import (
	"cmp"
	"math"
	"net/url"
	"reflect"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// State says whether a provider or a model may be used. Only Withdrawn is a decision of a person.
type State string

// The states of a model; a provider is available or withdrawn.
const (
	Measuring State = "measuring"
	Available State = "available"
	Withdrawn State = "withdrawn"
)

const (
	// ofProvider begins the name of all models of a provider in a rule.
	ofProvider = "provider:"
	// Fixed begins a mode that names one model.
	Fixed = "fixed:"
	// compatible is the only family whose servers can work without a credential.
	compatible = "openai-compatible"
	local      = "local"

	perMillion = 1_000_000
	// steps is the number of amounts that K16 tells apart within a cent (K16 LLD 2.1).
	steps = 10_000
)

// Provider is a company or a model server that answers calls.
type Provider struct {
	ID       string `json:"id"`
	Family   string `json:"family"`
	Endpoint string `json:"endpoint"`
	// Program is the certificate name of the companion in front of a server of the installation.
	Program       string   `json:"program,omitzero"`
	Location      string   `json:"location"`
	NoTraining    *bool    `json:"no_training,omitzero"`
	RetentionDays *int     `json:"retention_days,omitzero"`
	CredentialRef string   `json:"credential_ref,omitzero"`
	EgressHosts   []string `json:"egress_hosts,omitzero"`
	State         State    `json:"state,omitzero"`
	Revision      int      `json:"revision,omitzero"`
}

// fault says why a provider could not work as it is described, or nothing.
func (p Provider) fault() string {
	address, err := url.Parse(p.Endpoint)
	switch {
	case err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.RawQuery != "" || address.Fragment != "":
		return "endpoint is not the https address of a host"
	case p.Program != "" && p.Location != local:
		return "a program of the installation has the location local"
	case p.Misplaced():
		return "a provider with the location local names the program of the installation in front of it"
	case p.Program != "" && p.CredentialRef != "":
		return "a program of the installation gets no credential"
	case p.Program == "" && p.CredentialRef == "" && p.Family != compatible:
		return "a provider of this family needs credential_ref"
	}
	return ""
}

// Misplaced reports whether the provider counts as part of the installation although no program of the
// installation is in front of it. Nobody can enter such a one today. An old one gets no call (K10 LLD 3.1).
func (p Provider) Misplaced() bool { return p.Program == "" && p.Location == local }

// fixed returns what makes the provider the one that it is, by the names of the fields. Whoever admits its
// models in K04 has judged this.
func (p Provider) fixed() [][2]string {
	return [][2]string{
		{"endpoint", p.Endpoint}, {"program", p.Program}, {"family", p.Family}, {"location", p.Location},
	}
}

// onlyWithdrawnBy reports whether the next state of a provider differs in nothing but that it is withdrawn.
func (p Provider) onlyWithdrawnBy(next Provider) bool {
	p.State, p.Revision = Withdrawn, next.Revision
	if len(p.EgressHosts) == 0 && len(next.EgressHosts) == 0 {
		next.EgressHosts = p.EgressHosts // an empty list says the same as none
	}
	return reflect.DeepEqual(p, next)
}

// Prices are in cents of a euro. A pointer is nil when the administrator gave no price.
type Prices struct {
	InputPerMTok          float64  `json:"input_per_mtok_cents"`
	OutputPerMTok         *float64 `json:"output_per_mtok_cents,omitzero"`
	PerImage              *float64 `json:"per_image_cents,omitzero"`
	PerAudioSecond        *float64 `json:"per_audio_second_cents,omitzero"`
	PerThousandCharacters *float64 `json:"per_1000_characters_cents,omitzero"`
}

// Cost returns what a call with so many tokens costs, in cents of a euro. It is rounded up to the
// smallest amount that K16 counts, so that all who name the cost of a call name the same number.
func (p Prices) Cost(input, output int) float64 {
	cost := float64(input) * p.InputPerMTok
	if p.OutputPerMTok != nil {
		cost += float64(output) * *p.OutputPerMTok
	}
	// The small number takes away what the calculation with fractions adds by itself.
	return math.Ceil(cost*steps/perMillion-1e-6) / steps
}

// of returns the price that a capability needs besides the one for the input, and its name.
func (p Prices) of(capability string) (price *float64, name string) {
	switch capability {
	case "text":
		return p.OutputPerMTok, "output_per_mtok_cents"
	case "image-out":
		return p.PerImage, "per_image_cents"
	case "speech-in":
		return p.PerAudioSecond, "per_audio_second_cents"
	case "speech-out":
		return p.PerThousandCharacters, "per_1000_characters_cents"
	}
	return &p.InputPerMTok, "input_per_mtok_cents"
}

// Result is the result of one test set for one task type and one version of a model.
type Result struct {
	Version    string         `json:"version,omitzero"`
	Task       string         `json:"task"`
	TestSet    string         `json:"test_set"`
	Score      float64        `json:"score"`
	Cases      int            `json:"cases"`
	MeasuredAt wire.Timestamp `json:"measured_at"`
}

// Model is a model of a provider.
type Model struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	ProviderModel string `json:"provider_model,omitzero"`
	Version       string `json:"version,omitzero"`
	// ContextWindow counts tokens in and out together, MaxOutputTokens the longest answer.
	ContextWindow   int      `json:"context_window"`
	MaxOutputTokens int      `json:"max_output_tokens,omitzero"`
	Capabilities    []string `json:"capabilities"`
	Prices          Prices   `json:"prices"`
	// DataClasses are the operator's proposal; K04 can narrow them and K03 decides (I-19).
	DataClasses []string           `json:"data_classes_proposed"`
	State       State              `json:"state,omitzero"`
	Quality     map[string]float64 `json:"quality,omitzero"`
	Results     []Result           `json:"results,omitzero"`
	Revision    int                `json:"revision,omitzero"`
}

// fault says why a model does not fit, or nothing.
func (m Model) fault() string {
	if strings.HasPrefix(m.ID, ofProvider) {
		return "an id that begins with provider: would mean a provider in a rule"
	}
	if m.MaxOutputTokens > m.ContextWindow {
		return "max_output_tokens is larger than context_window"
	}
	for _, capability := range m.Capabilities {
		if price, name := m.Prices.of(capability); price == nil {
			return "the capability " + capability + " needs the price " + name
		}
	}
	return ""
}

// fixed returns what makes the model the one that it is, by the names of the fields.
func (m Model) fixed() [][2]string {
	return [][2]string{
		{"provider", m.Provider}, {"provider_model", cmp.Or(m.ProviderModel, m.ID)}, {"version", m.Version},
	}
}

// replaced returns the name of the first field that makes another provider or model of an entry, or nothing.
func replaced(before, next [][2]string) string {
	for index, field := range before {
		if field != next[index] {
			return field[0]
		}
	}
	return ""
}

// onlyWithdrawnBy reports whether the next state of a model differs in nothing but that it is withdrawn. Results
// come from nobody but the quality runner, so they do not count.
func (m Model) onlyWithdrawnBy(next Model) bool {
	m.State, m.Revision, m.Quality, m.Results = Withdrawn, next.Revision, next.Quality, next.Results
	return reflect.DeepEqual(m, next)
}

// WithResults returns the model with the newest result per task type of its version. They are what
// the state depends on, unless a person has withdrawn the model.
func (m Model) WithResults(results []Result) Model {
	m.Results, m.Quality = results, nil
	if len(results) > 0 {
		m.Quality = make(map[string]float64, len(results))
	}
	for _, result := range results {
		m.Quality[result.Task] = result.Score
	}
	switch {
	case m.State == Withdrawn:
	case len(results) > 0:
		m.State = Available
	default:
		m.State = Measuring
	}
	return m
}

// Named reports whether a rule means the model when it names a subject: the model itself or its provider.
func (m Model) Named(subject string) bool {
	return subject == m.ID || subject == ofProvider+m.Provider
}

// newest returns the result that counts for a task type, or nil.
func (m Model) newest(task string) *Result {
	for index := range m.Results {
		if m.Results[index].Task == task {
			return &m.Results[index]
		}
	}
	return nil
}
