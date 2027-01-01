// Package installation knows what the operator has connected with K11 (K11 LLD 2.5): the targets of
// actions with what K03 has to know about them, the tools with the way to them, and the domains of the
// organisation. An agent only names a target and a tool; everything else about them comes from here and
// from the manifest that K04 has admitted.
package installation

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// own is the end of the name of a target that belongs to the principal of the call, whoever that is.
const own = "/self"

// Tool is the way to a tool.
type Tool struct {
	// ID is the tool in K04, without its version.
	ID string `json:"id"`
	// Adapter is the unit that reaches it, by the name in its certificate.
	Adapter string `json:"adapter"`
	// Guardian stands in front of the tool; nil when none does.
	Guardian *Guardian `json:"guardian"`
	// LearnsPerson says that the adapter tells the tool for whom an action is. No adapter does yet, and it is no
	// setting: an operator could say it although it is not true.
	LearnsPerson bool `json:"-"`
}

// Guardian is a guardian of K20.
type Guardian struct {
	// Name is the one in its certificate.
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
}

// Target is something an action can reach.
type Target struct {
	// Name is what a task plan calls it: <system>:<resource>.
	Name string `json:"name"`
	// Tool is the only tool that reaches it.
	Tool string `json:"tool"`
	Kind string `json:"kind"`
	// Area is empty for a target of the principal's own; it belongs to the area of the call then.
	Area      wire.Area `json:"area"`
	DataClass string    `json:"data_class"`
	// Resource is what the tool calls it. It can be an address, so it is in no log.
	Resource string `json:"resource"`
}

// Own reports whether the target is the principal's own, e.g. graph:mailbox/self.
func (t Target) Own() bool { return strings.HasSuffix(t.Name, own) }

// Installation is what is connected.
type Installation struct {
	// Domains are the mail domains of the organisation.
	Domains []string

	tools   map[string]Tool
	targets map[string]Target
}

// New puts together what is connected. A target that nobody could reach, or whose area nobody would
// know, is an error: it would look like one that is there.
func New(domains []string, tools []Tool, targets []Target) (*Installation, error) {
	made := &Installation{
		Domains: slices.Clone(domains), tools: make(map[string]Tool, len(tools)),
		targets: make(map[string]Target, len(targets)),
	}
	for _, tool := range tools {
		if _, twice := made.tools[tool.ID]; twice {
			return nil, fmt.Errorf("the tool %s is there twice", tool.ID)
		}
		made.tools[tool.ID] = tool
	}
	if err := haveOneGuardian(tools); err != nil {
		return nil, err
	}
	for _, target := range targets {
		_, twice := made.targets[target.Name]
		_, reached := made.tools[target.Tool]
		switch {
		case twice:
			return nil, fmt.Errorf("the target %s is there twice", target.Name)
		case !reached:
			return nil, fmt.Errorf("the target %s has a tool that is not there: %s", target.Name, target.Tool)
		case !norm.NFC.IsNormalString(target.Resource):
			// Every text of an action is in this form, so none could ever name this place.
			return nil, fmt.Errorf("the resource of the target %s is not in the Unicode form NFC", target.Name)
		case target.Own() == (target.Area != ""):
			return nil, fmt.Errorf("the target %s has to name its area exactly when it is nobody's own", target.Name)
		}
		made.targets[target.Name] = target
	}
	return made, nil
}

// haveOneGuardian refuses a second tool with a guardian. A guardian stands before one tool, so the second tool would
// need another one. The event transport proves only that some guardian has spoken and not which one, so that one could
// say for the first that nothing was sent, and K11 would believe it (K20 LLD 5.1).
func haveOneGuardian(tools []Tool) error {
	guarded := ""
	for _, tool := range tools {
		switch {
		case tool.Guardian == nil:
		case guarded == "":
			guarded = tool.ID
		default:
			return fmt.Errorf("the tools %s and %s both have a guardian: only one tool can have one for now, because "+
				"a guardian stands before one tool, and K11 cannot tell yet which of two has reported a block",
				guarded, tool.ID)
		}
	}
	return nil
}

// Tool returns a tool by its ID.
func (i *Installation) Tool(id string) (Tool, bool) {
	found, known := i.tools[id]
	return found, known
}

// Adapters returns the units that reach the tools, each of them once.
func (i *Installation) Adapters() []string {
	var found []string
	for _, tool := range i.tools {
		found = append(found, tool.Adapter)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// Target returns a target by its name.
func (i *Installation) Target(name string) (Target, bool) {
	found, known := i.targets[name]
	return found, known
}

// Admission is what K04 says about one version of a tool in an area.
type Admission struct {
	Admitted bool
	// ActionTypes are those the admission allows; the manifest may offer more.
	ActionTypes []string
	// Autonomy is the highest one with which an agent may use the tool. K04 finds it from what the tool
	// proves and whether a guardian stands before it (K11 LLD 2.1).
	Autonomy Autonomy
	Manifest Manifest
}

// Autonomy says how much an agent does alone.
type Autonomy string

// The kinds of autonomy, from least to most.
const (
	Assist     Autonomy = "assist"
	Supervised Autonomy = "supervised"
	Unattended Autonomy = "unattended"
)

// ascending has the kinds of autonomy in their order.
var ascending = []Autonomy{Assist, Supervised, Unattended}

// Reaches reports whether the autonomy is at least as high as another one. An unknown one reaches
// nothing, and nothing reaches it.
func (a Autonomy) Reaches(other Autonomy) bool {
	wanted := slices.Index(ascending, other)
	return wanted >= 0 && slices.Index(ascending, a) >= wanted
}

// Manifest says what the tool is.
type Manifest struct {
	Protocol string `json:"protocol"`
	Endpoint string `json:"endpoint"`
	// Class says what the tool can prove: A, B or C (K11 LLD 2.1).
	Class string `json:"tool_class"`
	// Guarded says that a guardian has to stand in front of it.
	Guarded     bool     `json:"guardian"`
	ActionTypes []string `json:"action_types"`
	Outcome     Outcome  `json:"outcome"`
}

// Outcome is what the tool guarantees when its answer is lost (ADR-0034).
type Outcome struct {
	Guarantee Guarantee `json:"guarantee"`
	// IdempotencyHeader takes the key by which an idempotent tool knows a request again.
	IdempotencyHeader string `json:"idempotency_header"`
	// CorrelationField is where the log of a verifiable tool has the correlation value.
	CorrelationField string `json:"correlation_field"`
	// LogMaxLag is after how many seconds that log is complete at the latest.
	LogMaxLag int `json:"log_max_lag_s"`
}

// Guarantee is one of three.
type Guarantee string

// The guarantees of ADR-0034.
const (
	Idempotent   Guarantee = "idempotent"
	Verifiable   Guarantee = "verifiable"
	Unverifiable Guarantee = "unverifiable"
)

// Offers reports whether the tool offers an action type.
func (m Manifest) Offers(action string) bool { return slices.Contains(m.ActionTypes, action) }
