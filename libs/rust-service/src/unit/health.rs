//! Health of a unit: is it ready, since when, and why not. Everybody on the machine of the unit can
//! ask for it (`listener.rs`); what other components learn is in `reception.rs`.

mod listener;

use std::error::Error;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use mycelvion_contract::{Cause, Contract, lacking, with_causes};
use mycelvion_wire::Timestamp;
use serde::Serialize;
use tokio::time::sleep;

#[cfg(test)]
pub(super) use listener::ask;
pub(super) use listener::{open, probe, serve};

/// The time between two looks at the conditions when nobody asks.
const PAUSE: Duration = Duration::from_secs(10);

/// Returns why a condition does not hold, or `None`.
type Check = Arc<dyn Fn() -> Option<Cause> + Send + Sync>;

/// A condition with its name.
type Condition = (&'static str, Check);

/// Knows whether a unit can do its work.
pub struct Health {
    workload: &'static str,
    version: &'static str,
    known: Mutex<Known>,
    /// What the last look has found. It is locked during a look, so that they follow each other.
    found: Mutex<Found>,
}

/// What a unit has said about itself.
struct Known {
    /// Nothing as soon as the start has ended.
    start: Option<Start>,
    contracts: Vec<Provision>,
    conditions: Vec<Condition>,
    notices: Vec<Condition>,
}

/// What a start waits for, if it does.
#[derive(Clone, Default)]
struct Start {
    waits_for: String,
    missing: Option<Missing>,
}

/// Whether a unit is ready, and since when the looks have found that.
struct Found {
    is_ready: bool,
    since: Timestamp,
}

/// A contract and its version.
#[derive(Clone, Serialize)]
struct Provision {
    contract: String,
    version: String,
}

/// What a unit tells other components about its health (contract `k18.unit-health.v1`).
#[derive(Serialize)]
pub(super) struct State {
    ready: bool,
    /// When the unit has noticed that it is ready, or that it is not any more.
    since: Timestamp,
    /// The components without which the unit is not ready. A unit that is not ready and names
    /// nobody has a reason of its own.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    waits_for: Vec<Missing>,
}

/// A component that a unit waits for.
#[derive(Clone, PartialEq, Eq, Serialize)]
struct Missing {
    /// The name in its certificate, e.g. `k13` or `k18-database`.
    component: String,
    /// What the unit answers its own callers because of that.
    code: String,
}

/// The answer to a readiness check on the machine of the unit.
#[derive(Serialize)]
pub(super) struct Report {
    component: &'static str,
    version: &'static str,
    #[serde(flatten)]
    pub(super) state: State,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    reasons: Vec<String>,
    /// Faults that need an administrator although the unit still does its work.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    notices: Vec<String>,
}

impl Missing {
    /// Finds the component whose failure an error tells.
    fn behind(error: &(dyn Error + 'static)) -> Option<Self> {
        let problem = lacking(error)?;
        Some(Self {
            component: problem.provider()?.to_owned(),
            code: problem.code().to_owned(),
        })
    }
}

impl Health {
    /// Creates the health of a unit that is starting.
    pub(super) fn new(workload: &'static str, version: &'static str) -> Self {
        Self {
            workload,
            version,
            known: Mutex::new(Known {
                start: Some(Start::default()),
                contracts: Vec::new(),
                conditions: Vec::new(),
                notices: Vec::new(),
            }),
            found: Mutex::new(Found {
                is_ready: false,
                since: Timestamp::now(),
            }),
        }
    }

    fn known(&self) -> MutexGuard<'_, Known> {
        self.known.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Adds a condition for readiness. The check returns why it does not hold, or `None`: a text,
    /// or an error. When the reason is the failure of another component, it is a problem that names
    /// it ([`Problem::with_provider`](mycelvion_contract::Problem::with_provider)).
    pub fn add<R: Into<Cause>>(
        &self,
        name: &'static str,
        check: impl Fn() -> Option<R> + Send + Sync + 'static,
    ) {
        self.known().conditions.push(condition(name, check));
    }

    /// Adds a condition that does not decide about readiness: a unit works without it, but somebody
    /// has to know.
    pub fn add_notice<R: Into<Cause>>(
        &self,
        name: &'static str,
        check: impl Fn() -> Option<R> + Send + Sync + 'static,
    ) {
        self.known().notices.push(condition(name, check));
    }

    /// Ends the start and records what the unit provides.
    pub(super) fn started<'a>(&self, contracts: impl Iterator<Item = &'a Contract>) {
        let provision = |contract: &Contract| Provision {
            contract: contract.name().to_owned(),
            version: contract.version().to_owned(),
        };
        let mut known = self.known();
        known.start = None;
        known.contracts = contracts.map(provision).collect();
    }

    /// Records what the start waits for and why.
    pub(super) fn waits_for(&self, name: &str, error: &(dyn Error + 'static)) {
        self.known().start = Some(Start {
            waits_for: name.to_owned(),
            missing: Missing::behind(error),
        });
    }

    /// Records that the start waits no longer.
    pub(super) fn goes_on(&self) {
        self.known().start = Some(Start::default());
    }

    /// Looks at all conditions. What is known is not locked meanwhile, because that may take a
    /// moment.
    pub(super) fn report(&self) -> Report {
        let mut found = self.found.lock().unwrap_or_else(PoisonError::into_inner);
        let (start, conditions, notices) = {
            let known = self.known();
            let (conditions, notices) = (known.conditions.clone(), known.notices.clone());
            (known.start.clone(), conditions, notices)
        };
        let start = start.map(|start| {
            let reason = format!("starting {}", start.waits_for);
            (reason.trim_end().to_owned(), start.missing)
        });
        let mut reasons = Vec::new();
        let mut waits_for: Vec<Missing> = Vec::new();
        for (reason, missing) in start.into_iter().chain(failing(&conditions)) {
            reasons.push(reason);
            let missing = missing.filter(|missing| !waits_for.contains(missing));
            waits_for.extend(missing);
        }
        let is_ready = reasons.is_empty();
        if is_ready != found.is_ready {
            let since = Timestamp::now();
            *found = Found { is_ready, since };
        }
        Report {
            component: self.workload,
            version: self.version,
            state: State {
                ready: is_ready,
                since: found.since,
                waits_for,
            },
            reasons,
            notices: failing(&notices).map(|(reason, _)| reason).collect(),
        }
    }

    /// Reports whether the unit is ready, and the number of its notices.
    pub(super) fn summary(&self) -> (bool, usize) {
        let report = self.report();
        (report.state.ready, report.notices.len())
    }

    /// Looks at the conditions until the unit ends, so that it knows since when it is ready or not
    /// also when nobody asks.
    pub(super) async fn watch(self: Arc<Self>) -> Cause {
        loop {
            self.report();
            sleep(PAUSE).await;
        }
    }
}

/// Returns a condition whose reasons are errors.
fn condition<R: Into<Cause>>(
    name: &'static str,
    check: impl Fn() -> Option<R> + Send + Sync + 'static,
) -> Condition {
    (name, Arc::new(move || check().map(Into::<Cause>::into)))
}

/// Returns the reason of every condition that does not hold, with the component that is missing.
fn failing(conditions: &[Condition]) -> impl Iterator<Item = (String, Option<Missing>)> {
    conditions.iter().filter_map(|(name, check)| {
        let reason = check()?;
        let text = format!("{name}: {}", with_causes(reason.as_ref()));
        Some((text, Missing::behind(reason.as_ref())))
    })
}
