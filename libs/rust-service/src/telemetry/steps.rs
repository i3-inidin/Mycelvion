//! The steps of a run: requests a unit answered and requests it sent. Each is measured, and together
//! they show the way of a run through the components.

use std::time::{Duration, Instant, SystemTime};

use mycelvion_callctx::{Call, Token};
use mycelvion_contract::{Alert, Problem};
use serde_json::{Value, json};

use super::otlp::{Kind, named, nanoseconds};
use super::{Name, Telemetry};

/// The code of a step without an error.
const WORKED: &str = "ok";

/// The numbers the protocol uses for kinds and states.
const SERVED: u32 = 2;
const CALLED: u32 = 3;
const FAILED: u32 = 2;

/// The time at which a step began.
#[derive(Debug, Clone, Copy)]
pub(crate) struct Begin {
    time: SystemTime,
    clock: Instant,
}

impl Begin {
    pub(crate) fn now() -> Self {
        Self {
            time: SystemTime::now(),
            clock: Instant::now(),
        }
    }

    /// Returns the time that has passed since.
    pub(crate) fn elapsed(&self) -> Duration {
        self.clock.elapsed()
    }
}

/// One request as the unit saw it that answered or sent it.
pub(crate) struct Step<'a> {
    pub(crate) operation: &'a str,
    /// The workload on the other side; empty for an anonymous caller.
    pub(crate) peer: &'a str,
    /// The context. A request without one belongs to no run, so it is only measured.
    pub(crate) call: Option<&'a Call>,
    pub(crate) begin: Begin,
    /// The time until the answer was there. For a stream that is its beginning.
    pub(crate) duration: Duration,
    /// Why it did not work.
    pub(crate) problem: Option<&'a Problem>,
}

impl Telemetry {
    /// Reports a request that the unit answered.
    pub(crate) fn served(&self, step: &Step<'_>) {
        const ATTRIBUTES: &[Name] = &[Name::Operation, Name::Caller, Name::Code, Name::Alert];
        let timer = self.timer("requests.duration", ATTRIBUTES);
        let alert = step.problem.map_or(Alert::None, Problem::alert).text();
        let values = [step.operation, step.peer, step.code(), alert];
        timer.record(step.duration, &values);
        let token = step.call.and_then(|call| call.token.as_deref());
        if let (Some(agent), Some(problem)) = (token.and_then(Token::agent), step.problem) {
            self.refused(agent.as_str(), "", "", problem.code());
        }
        self.keep(step, SERVED, Name::Caller);
    }

    /// Counts what an agent wanted and did not get. A request with the token of an agent that ends
    /// with an error is counted without the unit. A unit calls this for a refusal inside an answer,
    /// or for an agent that it knows from somewhere else, with the tool and the type of the action
    /// as far as it knows them.
    pub fn refused(&self, agent: &str, tool: &str, action_type: &str, code: &str) {
        const ATTRIBUTES: &[Name] = &[Name::Agent, Name::Tool, Name::ActionType, Name::Code];
        let refusals = self.counter("refusals", "{refusal}", ATTRIBUTES);
        refusals.add(1, &[agent, tool, action_type, code]);
    }

    /// Reports a request that the unit sent to another component. What K15 does with an error of
    /// the other one is up to that component.
    pub(crate) fn called(&self, step: &Step<'_>) {
        const ATTRIBUTES: &[Name] = &[Name::Operation, Name::Provider, Name::Code];
        let timer = self.timer("calls.duration", ATTRIBUTES);
        timer.record(step.duration, &[step.operation, step.peer, step.code()]);
        self.keep(step, CALLED, Name::Provider);
    }

    /// Keeps a step for the collector.
    fn keep(&self, step: &Step<'_>, kind: u32, peer: Name) {
        let (Some(reporter), Some(call)) = (&self.0, step.call) else {
            return;
        };
        let mut attributes = vec![(Name::Run, call.run.as_str()), (peer, step.peer)];
        let origin = step.problem.map(Problem::origin);
        if let (Some(problem), Some(origin)) = (step.problem, &origin) {
            attributes.push((Name::Code, problem.code()));
            if origin.code != problem.code() {
                attributes.push((Name::Origin, &origin.code));
            }
        }
        let mut values = attributes.iter().map(|(_, value)| *value);
        let is_permitted = reporter.list.is_value(step.operation)
            && values.all(|value| reporter.list.is_value(value));
        if !is_permitted {
            reporter.state().lose(Kind::Step, 1);
            return;
        }
        let attributes = attributes.iter();
        let attributes = attributes.map(|(name, value)| named(name.text(), value));
        let mut entry = step.entry(call, &attributes.collect());
        entry["kind"] = json!(kind);
        reporter.keep(Kind::Step, entry);
    }
}

impl Step<'_> {
    fn code(&self) -> &str {
        self.problem.map_or(WORKED, Problem::code)
    }

    /// Returns the step in the form of the protocol.
    fn entry(&self, call: &Call, attributes: &Value) -> Value {
        let mut entry = json!({
            "traceId": call.trace.id(),
            "spanId": call.trace.step(),
            "name": self.operation,
            "startTimeUnixNano": nanoseconds(self.begin.time),
            "endTimeUnixNano": nanoseconds(self.begin.time + self.duration),
            "attributes": attributes,
            "status": {},
        });
        if let Some(parent) = call.trace.parent() {
            entry["parentSpanId"] = json!(parent);
        }
        if let Some(problem) = self.problem {
            entry["status"] = json!({"code": FAILED, "message": problem.code()});
        }
        entry
    }
}
