// Package reports tells the administrators how questions end: measurements for K15, and a line in the log for
// what did not work. Neither says who has asked or what (K05 LLD 6).
package reports

import (
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

const (
	// unplanned stands for the class of a question that never got a plan.
	unplanned = "unknown"
	// What can be late.
	firstClaim = "first_claim"
	complete   = "complete"
)

// target is how long an answer may take, for 95 of 100 (ADR-0040). It is no limit.
type target struct{ firstClaim, complete time.Duration }

// targets are those of the question classes.
var targets = map[planning.Class]target{
	planning.Simple:  {3 * time.Second, 6 * time.Second},
	planning.Complex: {5 * time.Second, 15 * time.Second},
}

// Reports measures how questions end. It implements asking.Reports.
type Reports struct {
	catalogue *problem.Catalogue
	log       *slog.Logger

	answers, firstClaims, steps                              telemetry.Timer
	late, dropped, abstained, impossible, unread, remembered telemetry.Counter
}

// New returns reports that go to the collector and to the log of a unit.
func New(to *telemetry.Reporter, log *slog.Logger, catalogue *problem.Catalogue) *Reports {
	return &Reports{
		catalogue: catalogue, log: log,
		answers:     to.Timer("answers.duration", telemetry.QuestionClass, telemetry.Outcome),
		firstClaims: to.Timer("answers.first_claim", telemetry.QuestionClass),
		steps:       to.Timer("answers.steps", telemetry.Kind, telemetry.QuestionClass),
		late:        to.Counter("answers.late", "{answer}", telemetry.Kind, telemetry.QuestionClass),
		dropped:     to.Counter("claims.dropped", "{claim}", telemetry.Kind),
		abstained:   to.Counter("answers.abstained", "{answer}", telemetry.Kind),
		impossible:  to.Counter("answers.impossible", "{answer}", telemetry.Kind, telemetry.Code),
		unread:      to.Counter("preferences.unread", "{answer}", telemetry.Code),
		remembered:  to.Counter("instructions.handled", "{instruction}", telemetry.Kind),
	}
}

// Ended implements asking.Reports.
func (r *Reports) Ended(result *asking.Result) {
	class := string(result.QuestionClass)
	if class == "" {
		class = unplanned
	}
	r.answers.Record(result.Duration, class, string(result.Answer.Outcome))
	for step, duration := range result.Steps {
		r.steps.Record(duration, string(step), class)
	}
	for reason, count := range result.Dropped {
		r.dropped.Add(count, string(reason))
	}
	r.compare(result, class)
	if result.Answer.Outcome == answers.Abstained {
		r.abstained.Add(1, string(result.Answer.Abstention))
	}
	r.memory(result)
	if result.Cause != nil {
		r.failed(result)
	}
}

// memory counts what the personal memory did not do, and what came of the wishes of the person.
func (r *Reports) memory(result *asking.Result) {
	if result.Unread != nil {
		code := failures.Code(r.catalogue, result.Unread)
		r.unread.Add(1, code)
		r.log.Warn("an answer does without the preferences of the person", "run", result.Run, "code", code,
			"error", result.Unread)
	}
	for _, each := range result.Answer.Remembered {
		r.remembered.Add(1, string(each.State))
	}
	for _, err := range result.Unstored {
		r.log.Warn("K12 has not stored what a person wants to be remembered", "run", result.Run,
			"code", failures.Code(r.catalogue, err), "error", err)
	}
}

// compare compares an answer with the target of its class.
func (r *Reports) compare(result *asking.Result, class string) {
	aim, known := targets[result.QuestionClass]
	if result.FirstClaim > 0 {
		r.firstClaims.Record(result.FirstClaim, class)
		if known && result.FirstClaim > aim.firstClaim {
			r.late.Add(1, firstClaim, class)
		}
	}
	if known && result.Duration > aim.complete {
		r.late.Add(1, complete, class)
	}
}

// failed counts a question that could not be answered. What the caller gets as an error is in the line of the
// request already; an answer that only says what is missing has its cause here.
func (r *Reports) failed(result *asking.Result) {
	code := failures.Code(r.catalogue, result.Cause)
	r.impossible.Add(1, string(result.Answer.Unavailable), code)
	if result.Refused == nil {
		r.log.Warn("a question has no answer, because a part does not work", "run", result.Run,
			"kind", string(result.Answer.Unavailable), "code", code, "error", result.Cause)
	}
}
