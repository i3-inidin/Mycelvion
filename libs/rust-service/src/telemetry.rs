//! Reports what a unit does to the observability component (K15): measurements, the steps of runs,
//! and log lines, as OpenTelemetry messages (OTLP over HTTP with JSON). Only names on a closed list
//! leave a unit, never content (K15 LLD 2).

mod measure;
mod names;
mod otlp;
mod report;
mod steps;
#[cfg(test)]
mod tests;

use std::collections::{BTreeMap, VecDeque};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::SystemTime;

use mycelvion_contract::Cause;
use mycelvion_wire::Id;
use serde_json::{Map, Value, json};
use tokio::sync::Notify;
use tracing::Level;

pub use measure::{Counter, Gauge, Timer};
pub use names::Name;

pub(crate) use names::List;
pub(crate) use report::Collector;
pub(crate) use steps::{Begin, Step};

use measure::Measured;
use otlp::{Kind, attribute, named, nanoseconds, text};

/// The steps, and also the log lines, that wait for the collector at most.
const MAX_WAITING: usize = 5000;

/// The steps or lines of one message.
const BATCH: usize = 500;

/// The digits of a trace.
const TRACE: usize = 32;

/// What a unit reports with. All copies stand for the same reports. The default one belongs to a
/// unit without a collector: it accepts everything and keeps nothing.
#[derive(Clone, Default)]
pub struct Telemetry(Option<Arc<Reporter>>);

/// Says which unit reports.
pub(crate) struct Source<'a> {
    pub(crate) installation: &'a str,
    pub(crate) workload: &'a str,
    pub(crate) version: &'a str,
}

/// Collects what a unit reports until it is sent.
struct Reporter {
    list: List,
    source: [Value; 5],
    /// The number of the unit's component, e.g. `k18`.
    component: String,
    /// What the names of all measurements begin with.
    prefix: String,
    started: SystemTime,
    /// Ends the pause between two reports when a full batch waits.
    wake: Notify,
    state: Mutex<State>,
}

/// A function that sets levels before a report.
type Before = Arc<dyn Fn() + Send + Sync>;

#[derive(Default)]
struct State {
    measured: BTreeMap<&'static str, Measured>,
    before: Vec<Before>,
    steps: VecDeque<Value>,
    lines: VecDeque<Value>,
    failure: Option<String>,
}

impl Telemetry {
    /// Returns what a unit reports with that starts now.
    pub(crate) fn new(source: &Source<'_>) -> Result<Self, Cause> {
        let number = source.workload.split('-').next();
        let number = number.unwrap_or(source.workload);
        Ok(Self(Some(Arc::new(Reporter {
            list: List::load()?,
            source: [
                named("service.namespace", "mycelvion"),
                named("service.name", source.workload),
                named("service.version", source.version),
                named("service.instance.id", Id::generate().as_str()),
                named("mycelvion.installation", source.installation),
            ],
            component: number.to_owned(),
            prefix: format!("mycelvion.{number}."),
            started: SystemTime::now(),
            wake: Notify::new(),
            state: Mutex::default(),
        }))))
    }

    /// Registers a function that runs before every report, for levels that change without an event
    /// in the unit, such as the age of something.
    pub fn before(&self, set: impl Fn() + Send + Sync + 'static) {
        if let Some(reporter) = &self.0 {
            reporter.state().before.push(Arc::new(set));
        }
    }

    /// Returns why the last report did not reach the collector, or `None`. A unit without a
    /// collector has nobody who sees its reports, which is a reason, too.
    pub(crate) fn failure(&self) -> Option<String> {
        match &self.0 {
            Some(reporter) => reporter.state().failure.clone(),
            None => Some("no collector is set (K15_COLLECTOR_ADDRESS)".to_owned()),
        }
    }

    /// Keeps a log line for the collector. Its fields are on the list and name nobody.
    pub(crate) fn line(&self, level: Level, message: &str, fields: &Map<String, Value>) {
        let Some(reporter) = &self.0 else { return };
        let trace = fields.get("trace").and_then(Value::as_str);
        let trace = trace.filter(|trace| trace.len() == TRACE);
        let others = fields.iter();
        let others = others.filter(|(name, _)| trace.is_none() || *name != "trace");
        let attributes = others.map(|(name, content)| attribute(name, content));
        let attributes: Value = attributes.collect();
        let mut entry = json!({
            "timeUnixNano": nanoseconds(SystemTime::now()),
            "severityNumber": severity(level),
            "severityText": level.as_str(),
            "body": text(message),
            "attributes": attributes,
        });
        if let Some(trace) = trace {
            entry["traceId"] = json!(trace);
        }
        reporter.keep(Kind::Line, entry);
    }
}

impl Reporter {
    fn state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Keeps a step or a line until it is sent. When too many wait, it is lost and counted: no unit
    /// stops its work because nobody takes its telemetry.
    fn keep(&self, kind: Kind, entry: Value) {
        let mut state = self.state();
        let waiting = state.waiting(kind);
        if waiting.len() >= MAX_WAITING {
            state.lose(kind, 1);
            return;
        }
        waiting.push_back(entry);
        if waiting.len().is_multiple_of(BATCH) {
            self.wake.notify_one();
        }
    }
}

impl State {
    /// Returns the steps or the lines that wait for the collector.
    fn waiting(&mut self, kind: Kind) -> &mut VecDeque<Value> {
        match kind {
            Kind::Step => &mut self.steps,
            _ => &mut self.lines,
        }
    }
}

/// Returns the number of the protocol for a level.
fn severity(level: Level) -> u32 {
    match level {
        Level::ERROR => 17,
        Level::WARN => 13,
        Level::INFO => 9,
        Level::DEBUG => 5,
        Level::TRACE => 1,
    }
}
